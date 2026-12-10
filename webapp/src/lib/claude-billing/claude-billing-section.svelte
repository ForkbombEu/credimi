<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { TriangleAlertIcon } from '@lucide/svelte';
	import PublishedStatus from '$lib/layout/published-status.svelte';
	import { formatExecutionTimestamp } from '$lib/scoreboard/extras/format-date';
	import { confirm } from '$lib/utils';
	import { formatExecutionDate } from '$lib/workflows/format-execution-time';
	import { onMount } from 'svelte';

	import type { OrganizationsResponse } from '@/pocketbase/types';

	import Alert from '@/components/ui-custom/alert.svelte';
	import Button from '@/components/ui-custom/button.svelte';
	import SectionTitle from '@/components/ui-custom/sectionTitle.svelte';
	import Sheet from '@/components/ui-custom/sheet.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import { Input } from '@/components/ui/input';
	import * as Select from '@/components/ui/select';
	import * as Table from '@/components/ui/table';
	import { getLocale, m } from '@/i18n';
	import { verifyUserRole } from '@/organizations';

	import {
		getClaudeBilling,
		getClaudeUsage,
		linkClaude,
		setClaudeBudget,
		unlinkClaude,
		type ClaudeBilling,
		type ClaudeUsage
	} from './api';

	//

	type Props = {
		/** The caller's organization: only its owners link, unlink and set the budget. */
		organization: Pick<OrganizationsResponse, 'id'>;
		/** Called after the owner unlinks or changes the budget. */
		onChange?: () => void;
	};

	let { organization, onChange }: Props = $props();

	/** The daily budgets an owner picks from; 0 is no limit. */
	const budgetPresets = [0, 100_000, 500_000, 1_000_000, 5_000_000];

	/** The link state; undefined while loading, null when claude billing is off on this Credimi. */
	let billing = $state<ClaudeBilling | null>();
	let loadError = $state('');
	/** Whether the caller owns their organization; undefined until known. */
	let isOwner = $state<boolean>();
	let busy = $state(false);
	/** Whether the link request is in flight; it shows the Link button's spinner. */
	let linking = $state(false);
	let actionError = $state('');
	/** The custom budget field; null while an owner picks a preset. */
	let customBudget = $state<string | null>(null);
	let usage = $state<Promise<ClaudeUsage>>();

	const tokens = new Intl.NumberFormat(getLocale());

	/** The presets, plus a budget set to another value through the API. */
	const budgetOptions = $derived(
		billing && !budgetPresets.includes(billing.daily_tokens)
			? [...budgetPresets, billing.daily_tokens].sort((a, b) => a - b)
			: budgetPresets
	);

	async function load() {
		const res = await getClaudeBilling();
		if (res.isErr) {
			if (res.error.status === 404 && res.error.reason === 'not_enabled') billing = null;
			else if (billing) actionError = res.error.message;
			else loadError = res.error.message;
			return;
		}
		billing = res.value;
	}

	onMount(() => {
		void load();
		verifyUserRole(organization.id, ['owner'])
			.then((res) => (isOwner = res.hasRole))
			.catch(() => (isOwner = false));
	});

	function openUsage(open: boolean) {
		if (open) usage = loadUsage();
	}

	function loadUsage(): Promise<ClaudeUsage> {
		return getClaudeUsage().then((res) => {
			if (res.isErr) throw new Error(res.error.message);
			return res.value;
		});
	}

	async function link() {
		if (busy) return;
		busy = true;
		linking = true;
		actionError = '';
		const res = await linkClaude();
		if (res.isErr) {
			busy = false;
			linking = false;
			actionError = res.error.message;
			return;
		}
		window.location.assign(res.value.redirect);
	}

	async function unlink() {
		if (busy) return;
		const ok = await confirm({
			title: m.Claude_billing_unlink_title(),
			message: m.Claude_billing_unlink_warning(),
			confirmLabel: m.Claude_billing_unlink(),
			cancelLabel: m.Cancel(),
			destructive: true
		});
		if (!ok) return;
		busy = true;
		actionError = '';
		const res = await unlinkClaude();
		busy = false;
		if (res.isErr) {
			actionError = res.error.message;
			return;
		}
		onChange?.();
		await load();
	}

	/** The value of the select's last item, which opens the custom budget field. */
	const customBudgetValue = 'custom';
	const maxDailyTokens = 100_000_000;

	/** Whether the custom field holds a whole number the API accepts. */
	const customBudgetValid = $derived(
		customBudget !== null &&
			/^\d+$/.test(customBudget.trim()) &&
			Number(customBudget.trim()) <= maxDailyTokens
	);

	function selectBudget(value: string) {
		if (value === customBudgetValue) {
			customBudget = '';
			return;
		}
		customBudget = null;
		void saveBudget(Number(value));
	}

	async function saveCustomBudget(event: SubmitEvent) {
		event.preventDefault();
		if (!customBudgetValid) return;
		if (await saveBudget(Number(customBudget!.trim()))) customBudget = null;
	}

	/** Saves the daily budget; returns whether it is saved. */
	async function saveBudget(dailyTokens: number): Promise<boolean> {
		if (busy || !billing) return false;
		if (dailyTokens === billing.daily_tokens) return true;
		busy = true;
		actionError = '';
		const res = await setClaudeBudget(dailyTokens);
		busy = false;
		if (res.isErr) {
			actionError = res.error.message;
			return false;
		}
		onChange?.();
		billing = res.value;
		return true;
	}

	function budgetLabel(value: number): string {
		return value === 0
			? m.Claude_billing_no_limit()
			: m.Claude_billing_token_amount({ count: tokens.format(value) });
	}

	function day(value: string): string {
		const [y, mo, d] = value.split('-');
		return `${d}/${mo}/${y}`;
	}

	/** The message of a stored link error code; undefined for a code Credimi does not know. */
	function claudeLinkErrorText(code: string): string | undefined {
		switch (code) {
			case 'access_denied':
				return m.Claude_link_denied();
			case 'user_profile_already_linked':
				return m.Claude_link_already_linked_elsewhere();
			case 'unlinked_in_claude_console':
				return m.Claude_link_unlinked_in_console();
			case 'unlinked_idle':
				return m.Claude_link_unlinked_idle();
			case 'user_profile_billing_not_authorized':
				return m.Claude_link_billing_not_authorized();
			case 'user_profile_not_billable':
				return m.Claude_link_not_billable();
			default:
				return undefined;
		}
	}
</script>

<svelte:window
	onpageshow={(e) => {
		if (e.persisted) {
			busy = false;
			linking = false;
		}
	}}
/>

{#if billing === undefined && loadError}
	<p class="mt-12 text-sm text-destructive" role="alert">{loadError}</p>
{:else if billing}
	{@const linked = billing.status === 'linked'}
	{@const linkedAt = formatExecutionDate(billing.linked_at) ?? ''}
	<section class="mt-12 space-y-4" aria-label={m.Claude_billing()}>
		<SectionTitle
			title={m.Claude_billing()}
			tag="h3"
			description={m.Claude_billing_description()}
		>
			{#snippet right()}
				{#if isOwner && linked}
					<Button variant="outline" onclick={unlink} disabled={busy}>
						{m.Claude_billing_unlink()}
					</Button>
				{:else if isOwner}
					<Button onclick={link} disabled={busy}>
						{#if linking}
							<Spinner size={14} />
						{/if}
						{m.Claude_billing_link()}
					</Button>
				{/if}
			{/snippet}
		</SectionTitle>

		<div class="flex items-center gap-2 text-sm font-medium">
			<PublishedStatus
				item={{ published: linked }}
				privateDisplay={billing.error ? 'warning' : 'muted'}
			/>
			{#if !linked}
				{m.Claude_billing_not_linked()}
			{:else if billing.linked_by_name}
				{m.Claude_billing_linked_by({ name: billing.linked_by_name, date: linkedAt })}
			{:else}
				{m.Claude_billing_linked_on({ date: linkedAt })}
			{/if}
		</div>

		{#if billing.error}
			{@const errorText = claudeLinkErrorText(billing.error)}
			<Alert variant="warning" icon={TriangleAlertIcon}>
				{#if errorText}
					<p class="text-sm">{errorText}</p>
				{:else}
					<p class="text-sm break-words">
						{m.Claude_link_anthropic_error()}
						<span class="font-mono">{billing.error}</span>
					</p>
				{/if}
			</Alert>
		{/if}

		<dl class="grid gap-4 text-sm sm:grid-cols-2">
			<div class="space-y-1">
				<dt class="text-muted-foreground">{m.Claude_billing_used_today()}</dt>
				<dd class="font-medium">
					{#if billing.daily_tokens > 0}
						{m.Claude_billing_used_of({
							used: tokens.format(billing.used_today),
							limit: tokens.format(billing.daily_tokens)
						})}
					{:else}
						{tokens.format(billing.used_today)}
					{/if}
				</dd>
			</div>
			<div class="space-y-1">
				<dt class="text-muted-foreground" id="claude-daily-budget">
					{m.Claude_billing_daily_budget()}
				</dt>
				<dd class="font-medium">
					{#if isOwner}
						<div class="flex flex-wrap items-center gap-2">
							<Select.Root
								type="single"
								bind:value={
									() => String(billing!.daily_tokens),
									(value) => selectBudget(value)
								}
								disabled={busy}
							>
								<Select.Trigger class="w-48" aria-labelledby="claude-daily-budget">
									{budgetLabel(billing.daily_tokens)}
								</Select.Trigger>
								<Select.Content>
									{#each budgetOptions as value (value)}
										<Select.Item
											value={String(value)}
											label={budgetLabel(value)}
										>
											{budgetLabel(value)}
										</Select.Item>
									{/each}
									<Select.Separator />
									<Select.Item
										value={customBudgetValue}
										label={m.Claude_billing_custom_budget()}
									>
										{m.Claude_billing_custom_budget()}
									</Select.Item>
								</Select.Content>
							</Select.Root>
							{#if customBudget !== null}
								<form class="flex items-center gap-2" onsubmit={saveCustomBudget}>
									<Input
										type="text"
										inputmode="numeric"
										class="w-40"
										placeholder={m.Claude_billing_custom_budget_placeholder()}
										aria-label={m.Claude_billing_custom_budget_placeholder()}
										bind:value={customBudget}
									/>
									<Button type="submit" disabled={busy || !customBudgetValid}>
										{m.Save()}
									</Button>
									<Button
										variant="ghost"
										onclick={() => (customBudget = null)}
										disabled={busy}
									>
										{m.Cancel()}
									</Button>
								</form>
							{/if}
						</div>
					{:else}
						{budgetLabel(billing.daily_tokens)}
					{/if}
				</dd>
			</div>
		</dl>

		{#if actionError}
			<p class="text-sm text-destructive" role="alert">{actionError}</p>
		{/if}

		{#if isOwner === false}
			<p class="text-sm text-muted-foreground">{m.Claude_billing_member_note()}</p>
		{:else if isOwner}
			<Sheet
				title={m.Claude_billing_usage()}
				class="w-full sm:w-[44rem]"
				contentClass="space-y-6 pt-4"
				onOpenChange={openUsage}
			>
				{#snippet trigger({ sheetTriggerAttributes })}
					<Button variant="link" class="h-auto px-0" {...sheetTriggerAttributes}>
						{m.Claude_billing_see_usage()}
					</Button>
				{/snippet}
				{#snippet content()}
					{#await usage}
						<div class="flex items-center gap-2 py-2">
							<Spinner size={16} />
							<T class="text-muted-foreground">{m.Loading()}</T>
						</div>
					{:then value}
						{#if value}
							{@const usedDays = value.days.filter((d) => d.requests > 0)}
							<div class={['space-y-2', { hidden: usedDays.length === 0 }]}>
								<T class="text-sm font-medium">{m.Claude_billing_days()}</T>
								<Table.Root>
									<Table.Header>
										<Table.Row>
											<Table.Head>{m.Claude_billing_day()}</Table.Head>
											<Table.Head class="text-right">
												{m.Claude_billing_tokens()}
											</Table.Head>
											<Table.Head class="text-right">
												{m.Claude_billing_requests()}
											</Table.Head>
										</Table.Row>
									</Table.Header>
									<Table.Body>
										{#each usedDays as d (d.day)}
											<Table.Row>
												<Table.Cell class="font-mono"
													>{day(d.day)}</Table.Cell
												>
												<Table.Cell class="text-right">
													{tokens.format(d.tokens)}
												</Table.Cell>
												<Table.Cell class="text-right font-mono">
													{d.requests}
												</Table.Cell>
											</Table.Row>
										{/each}
									</Table.Body>
								</Table.Root>
							</div>

							<div class="space-y-2">
								<T class="text-sm font-medium">{m.Claude_billing_sessions()}</T>
								{#if value.sessions.length === 0}
									<p class="text-sm text-muted-foreground">
										{m.Claude_billing_no_sessions()}
									</p>
								{:else}
									<Table.Root>
										<Table.Header>
											<Table.Row>
												<Table.Head>{m.Claude_billing_session()}</Table.Head
												>
												<Table.Head>{m.Claude_billing_author()}</Table.Head>
												<Table.Head>{m.Claude_billing_model()}</Table.Head>
												<Table.Head
													>{m.Claude_billing_first_request()}</Table.Head
												>
												<Table.Head
													>{m.Claude_billing_last_request()}</Table.Head
												>
												<Table.Head class="text-right">
													{m.Claude_billing_tokens()}
												</Table.Head>
												<Table.Head class="text-right">
													{m.Claude_billing_requests()}
												</Table.Head>
											</Table.Row>
										</Table.Header>
										<Table.Body>
											{#each value.sessions as s (s.session_id)}
												<Table.Row>
													<Table.Cell
														class="max-w-32 truncate font-mono"
														title={s.session_id}
													>
														{s.session_id}
													</Table.Cell>
													<Table.Cell>{s.actor_name}</Table.Cell>
													<Table.Cell class="font-mono"
														>{s.model}</Table.Cell
													>
													<Table.Cell class="font-mono">
														{formatExecutionTimestamp(s.first_at)}
													</Table.Cell>
													<Table.Cell class="font-mono">
														{formatExecutionTimestamp(s.last_at)}
													</Table.Cell>
													<Table.Cell class="text-right">
														{tokens.format(s.tokens)}
													</Table.Cell>
													<Table.Cell class="text-right font-mono">
														{s.requests}
													</Table.Cell>
												</Table.Row>
											{/each}
										</Table.Body>
									</Table.Root>
								{/if}
							</div>
						{/if}
					{:catch error}
						<p class="text-sm text-destructive" role="alert">{error.message}</p>
					{/await}
				{/snippet}
			</Sheet>
		{/if}
	</section>
{/if}
