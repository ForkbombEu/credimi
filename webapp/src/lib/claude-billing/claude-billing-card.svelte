<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { ChevronDownIcon, LinkIcon, TriangleAlertIcon, UnlinkIcon } from '@lucide/svelte';
	import { confirm } from '$lib/utils';
	import { formatExecutionDate } from '$lib/workflows/format-execution-time';
	import { onMount } from 'svelte';

	import type { OrganizationsResponse } from '@/pocketbase/types';

	import Alert from '@/components/ui-custom/alert.svelte';
	import Button from '@/components/ui-custom/button.svelte';
	import Card from '@/components/ui-custom/card.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import * as Collapsible from '@/components/ui/collapsible';
	import { Input } from '@/components/ui/input';
	import { Label } from '@/components/ui/label';
	import * as Table from '@/components/ui/table';
	import { m } from '@/i18n';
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
	};

	let { organization }: Props = $props();

	/** The link state; undefined while loading, null when claude billing is off on this Credimi. */
	let billing = $state<ClaudeBilling | null>();
	let loadError = $state('');
	/** Whether the caller owns their organization; undefined until known. */
	let isOwner = $state<boolean>();
	let busy = $state(false);
	let actionError = $state('');
	/** The budget input; null while the input is empty. */
	let dailyTokens = $state<number | null>(0);
	let usageOpen = $state(false);
	let usage = $state<Promise<ClaudeUsage>>();

	async function load() {
		const res = await getClaudeBilling();
		if (res.isErr) {
			if (res.error.status === 404 && res.error.reason === 'not_enabled') billing = null;
			else loadError = res.error.message;
			return;
		}
		show(res.value);
	}

	function show(value: ClaudeBilling) {
		billing = value;
		dailyTokens = value.daily_tokens;
	}

	onMount(() => {
		void load();
		verifyUserRole(organization.id, ['owner'])
			.then((res) => (isOwner = res.hasRole))
			.catch(() => (isOwner = false));
	});

	function openUsage(open: boolean) {
		if (open && !usage) usage = loadUsage();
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
		actionError = '';
		const res = await linkClaude();
		if (res.isErr) {
			busy = false;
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
		await load();
	}

	async function saveBudget(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		busy = true;
		actionError = '';
		const res = await setClaudeBudget(dailyTokens ?? 0);
		busy = false;
		if (res.isErr) {
			actionError = res.error.message;
			return;
		}
		show(res.value);
	}

	function day(value: string): string {
		const [y, mo, d] = value.split('-');
		return `${d}/${mo}/${y}`;
	}

	const tokens = new Intl.NumberFormat('en-GB');
</script>

{#if billing === undefined && loadError}
	<p class="text-sm text-destructive" role="alert">{loadError}</p>
{:else if billing}
	{@const linked = billing.status === 'linked'}
	{@const linkedAt = formatExecutionDate(billing.linked_at) ?? ''}
	<Card class="mt-6" contentClass="space-y-4">
		{#snippet header()}
			<T tag="h3">{m.Claude_billing()}</T>
		{/snippet}

		<p class="text-sm text-muted-foreground">{m.Claude_billing_description()}</p>

		<p class="text-sm font-medium">
			{#if !linked}
				{m.Claude_billing_not_linked()}
			{:else if billing.linked_by_name}
				{m.Claude_billing_linked_by({ name: billing.linked_by_name, date: linkedAt })}
			{:else}
				{m.Claude_billing_linked_on({ date: linkedAt })}
			{/if}
		</p>

		{#if billing.error}
			<Alert variant="warning" icon={TriangleAlertIcon}>
				<p class="font-mono text-sm break-words">{billing.error}</p>
			</Alert>
		{/if}

		<p class="text-sm">
			{m.Claude_billing_used_today()}:
			<span class="font-mono">{tokens.format(billing.used_today)}</span>
			{#if billing.daily_tokens > 0}
				/ <span class="font-mono">{tokens.format(billing.daily_tokens)}</span>
			{/if}
		</p>

		{#if isOwner === false}
			<p class="text-sm text-muted-foreground">{m.Claude_billing_member_note()}</p>
		{:else if isOwner}
			<div class="flex justify-start">
				{#if linked}
					<Button variant="outline" onclick={unlink} disabled={busy}>
						<UnlinkIcon />
						{m.Claude_billing_unlink()}
					</Button>
				{:else}
					<Button onclick={link} disabled={busy}>
						{#if busy}
							<Spinner size={14} />
						{:else}
							<LinkIcon />
						{/if}
						{m.Claude_billing_link()}
					</Button>
				{/if}
			</div>

			<form class="flex items-end gap-2" onsubmit={saveBudget}>
				<div class="space-y-1">
					<Label for="claude-daily-tokens">{m.Claude_billing_daily_budget()}</Label>
					<Input
						id="claude-daily-tokens"
						type="number"
						min={0}
						max={100000000}
						step={1}
						class="w-48 font-mono"
						bind:value={dailyTokens}
					/>
				</div>
				<Button type="submit" variant="outline" disabled={busy}>{m.Save()}</Button>
			</form>

			{#if actionError}
				<p class="text-sm text-destructive" role="alert">{actionError}</p>
			{/if}

			<Collapsible.Root bind:open={usageOpen} onOpenChange={openUsage}>
				<Collapsible.Trigger class="flex items-center gap-1 text-sm font-medium">
					<ChevronDownIcon
						class={['size-4 transition-transform', { 'rotate-180': usageOpen }]}
					/>
					{m.Claude_billing_usage()}
				</Collapsible.Trigger>
				<Collapsible.Content class="space-y-4 pt-2">
					{#await usage}
						<div class="flex items-center gap-2 py-2">
							<Spinner size={16} />
							<T class="text-muted-foreground">{m.Loading()}</T>
						</div>
					{:then value}
						{#if value}
							<div class="space-y-2">
								<T class="text-sm font-medium">{m.Claude_billing_days()}</T>
								<div class="max-h-80 overflow-auto">
									<Table.Root>
										<Table.Header>
											<Table.Row>
												<Table.Head>{m.Claude_billing_day()}</Table.Head>
												<Table.Head class="text-right"
													>{m.Claude_billing_tokens()}</Table.Head
												>
												<Table.Head class="text-right"
													>{m.Claude_billing_requests()}</Table.Head
												>
											</Table.Row>
										</Table.Header>
										<Table.Body>
											{#each value.days as d (d.day)}
												<Table.Row>
													<Table.Cell class="font-mono"
														>{day(d.day)}</Table.Cell
													>
													<Table.Cell class="text-right font-mono"
														>{tokens.format(d.tokens)}</Table.Cell
													>
													<Table.Cell class="text-right font-mono"
														>{d.requests}</Table.Cell
													>
												</Table.Row>
											{/each}
										</Table.Body>
									</Table.Root>
								</div>
							</div>

							<div class="space-y-2">
								<T class="text-sm font-medium">{m.Claude_billing_sessions()}</T>
								{#if value.sessions.length === 0}
									<p class="text-sm text-muted-foreground">
										{m.Claude_billing_no_sessions()}
									</p>
								{:else}
									<div class="overflow-auto">
										<Table.Root>
											<Table.Header>
												<Table.Row>
													<Table.Head
														>{m.Claude_billing_session()}</Table.Head
													>
													<Table.Head
														>{m.Claude_billing_author()}</Table.Head
													>
													<Table.Head
														>{m.Claude_billing_model()}</Table.Head
													>
													<Table.Head
														>{m.Claude_billing_first_request()}</Table.Head
													>
													<Table.Head
														>{m.Claude_billing_last_request()}</Table.Head
													>
													<Table.Head class="text-right"
														>{m.Claude_billing_tokens()}</Table.Head
													>
													<Table.Head class="text-right"
														>{m.Claude_billing_requests()}</Table.Head
													>
												</Table.Row>
											</Table.Header>
											<Table.Body>
												{#each value.sessions as s (s.session_id)}
													<Table.Row>
														<Table.Cell class="font-mono"
															>{s.session_id}</Table.Cell
														>
														<Table.Cell>{s.actor_name}</Table.Cell>
														<Table.Cell class="font-mono"
															>{s.model}</Table.Cell
														>
														<Table.Cell class="font-mono"
															>{formatExecutionDate(
																s.first_at
															)}</Table.Cell
														>
														<Table.Cell class="font-mono"
															>{formatExecutionDate(
																s.last_at
															)}</Table.Cell
														>
														<Table.Cell class="text-right font-mono"
															>{tokens.format(s.tokens)}</Table.Cell
														>
														<Table.Cell class="text-right font-mono"
															>{s.requests}</Table.Cell
														>
													</Table.Row>
												{/each}
											</Table.Body>
										</Table.Root>
									</div>
								{/if}
							</div>
						{/if}
					{:catch error}
						<p class="text-sm text-destructive" role="alert">{error.message}</p>
					{/await}
				</Collapsible.Content>
			</Collapsible.Root>
		{/if}
	</Card>
{/if}
