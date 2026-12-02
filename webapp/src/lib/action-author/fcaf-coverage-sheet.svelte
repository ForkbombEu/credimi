<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { Result } from 'true-myth/result';

	import { ListChecksIcon } from '@lucide/svelte';
	import { confirm } from '$lib/utils';

	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Alert from '@/components/ui-custom/alert.svelte';
	import Button from '@/components/ui-custom/button.svelte';
	import Sheet from '@/components/ui-custom/sheet.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import { Badge } from '@/components/ui/badge';
	import { m } from '@/i18n';
	import { verifyUserRole } from '@/organizations';

	import {
		discardFcafAction,
		getFcafCoverage,
		keepFcafAction,
		type ApiFailure,
		type FcafActionReviewResult,
		type FcafCoverage,
		type FcafRoleCoverage
	} from './api';
	import { walletPath } from './builds';
	import {
		affectedScenarios,
		coverageCounts,
		coverageLabel,
		coverageVariant,
		coverageVerdict,
		groupFixtures,
		headlineMono,
		headlineRequests,
		percent,
		roleHeadline,
		roleRunBadge,
		runSummaryLine,
		shortFixture,
		verifiedByPipeline
	} from './fcaf';
	import FcafRunForm from './fcaf-run-form.svelte';

	//

	type Props = {
		wallet: WalletsResponse;
		/** The wallet's organization, whose path names the wallet. */
		walletOwner: Pick<OrganizationsResponse, 'canonified_name'>;
		/** The caller's organization: only its owners run FCAF pipelines. */
		organization: Pick<OrganizationsResponse, 'id'>;
	};

	let { wallet, walletOwner, organization }: Props = $props();

	let open = $state(false);
	let coverage = $state<Promise<FcafCoverage>>();
	/** Whether the caller owns their organization; undefined until known. */
	let isOwner = $state<boolean>();
	/** The role whose unreviewed action is being kept or discarded, empty when none. */
	let reviewing = $state('');
	/** Why keeping or discarding a role's action failed, per role. */
	let reviewErrors = $state<Record<string, string>>({});
	/** The roles whose agent's note is shown whole. */
	let expandedNotes = $state<Record<string, boolean>>({});

	function loadCoverage(): Promise<FcafCoverage> {
		return getFcafCoverage(walletPath(walletOwner, wallet)).then((res) => {
			if (res.isErr) throw new Error(res.error.message);
			return res.value;
		});
	}

	$effect(() => {
		if (!open) return;
		coverage = loadCoverage();
		reviewErrors = {};
		isOwner = undefined;
		verifyUserRole(organization.id, ['owner'])
			.then((res) => (isOwner = res.hasRole))
			.catch(() => (isOwner = false));
	});

	async function review(
		role: FcafRoleCoverage,
		send: (action: string) => Promise<Result<FcafActionReviewResult, ApiFailure>>
	) {
		if (reviewing) return;
		reviewing = role.role;
		reviewErrors[role.role] = '';
		const res = await send(role.action);
		reviewing = '';
		if (res.isErr) {
			reviewErrors[role.role] = res.error.message;
			return;
		}
		coverage = loadCoverage();
	}

	async function discard(role: FcafRoleCoverage) {
		const ok = await confirm({
			title: m.Fcaf_discard_title(),
			message: role.discard_restores
				? m.Fcaf_discard_restore_warning()
				: m.Fcaf_discard_warning(),
			confirmLabel: m.Fcaf_discard_action(),
			cancelLabel: m.Cancel(),
			destructive: true
		});
		if (ok) await review(role, discardFcafAction);
	}
</script>

<Sheet bind:open title={m.Fcaf_coverage()} class="!w-[min(100vw,32rem)]">
	{#snippet trigger({ sheetTriggerAttributes })}
		<Button variant="outline" size="sm" {...sheetTriggerAttributes}>
			<ListChecksIcon />
			{m.Fcaf_coverage()}
		</Button>
	{/snippet}

	{#snippet content()}
		<div class="mb-3">
			{#if isOwner}
				<FcafRunForm {wallet} {walletOwner} />
			{:else if isOwner === false}
				<p class="text-xs text-muted-foreground">{m.Fcaf_run_owners_only()}</p>
			{/if}
		</div>

		{#await coverage}
			<div class="flex items-center justify-center gap-2 py-6">
				<Spinner size={16} />
				<T class="text-muted-foreground">{m.Loading()}</T>
			</div>
		{:then result}
			{#if result}
				{@const {
					total,
					written,
					incomplete,
					recorded,
					supported,
					verified,
					verdicts,
					unreviewed
				} = coverageCounts(result.roles)}
				{@const scenarios = affectedScenarios(result.roles)}
				<div class="space-y-3 text-sm">
					{#each result.warnings as warning (warning)}
						<Alert variant="warning">
							<p class="break-words">{warning}</p>
						</Alert>
					{/each}

					{#if result.run_summary}
						<p class="flex flex-wrap items-baseline gap-x-2">
							<span class="font-medium">{m.Fcaf_run_last()}</span>
							<span>{runSummaryLine(result.run_summary)}</span>
							{#if result.run_url}
								<a
									href={result.run_url}
									target="_blank"
									rel="noreferrer"
									class="text-primary hover:underline"
								>
									{m.Fcaf_run_see()}
								</a>
							{/if}
						</p>
					{/if}

					{#if scenarios.length && isOwner}
						<div class="space-y-2 rounded-md border p-3">
							<p class="font-medium">{m.Fcaf_rerun_affected()}</p>
							<p class="text-xs text-muted-foreground">
								{m.Fcaf_rerun_affected_description()}
							</p>
							<p class="text-xs break-words">
								{scenarios.map(shortFixture).join(' · ')}
							</p>
							<FcafRunForm
								{wallet}
								{walletOwner}
								{scenarios}
								label={m.Fcaf_rerun_scenarios()}
							/>
						</div>
					{/if}

					<div class="text-xs text-muted-foreground">
						<p>
							{m.Fcaf_coverage_written({
								written,
								total,
								percent: percent(written, total)
							})}
						</p>
						<p>
							{m.Fcaf_coverage_verified({
								verified,
								written,
								percent: percent(verified, written)
							})}
						</p>
						{#if verified > 0}
							<p>{m.Fcaf_coverage_pipeline_verdicts(verdicts)}</p>
						{/if}
						<p>
							{m.Fcaf_coverage_supported({
								supported,
								recorded,
								percent: percent(supported, recorded)
							})}
						</p>
						{#if written - incomplete > recorded}
							<p>
								{m.Fcaf_coverage_unrecorded_count({
									count: written - incomplete - recorded
								})}
							</p>
						{/if}
						{#if unreviewed > 0}
							<p>{m.Fcaf_coverage_unreviewed({ count: unreviewed })}</p>
						{/if}
					</div>

					<ul class="space-y-2">
						{#each result.roles as role (role.role)}
							{@const verdict = coverageVerdict(role)}
							{@const runBadge = roleRunBadge(role)}
							{@const pipeline = verifiedByPipeline(role)}
							{@const headline = roleHeadline(role)}
							{@const mono = headlineMono(role)}
							{@const requests = headlineRequests(role)}
							<li class="space-y-1 rounded-md border p-3">
								<div class="flex items-center justify-between gap-2">
									<span class="truncate font-mono text-xs">{role.role}</span>
									<div class="flex shrink-0 flex-wrap justify-end gap-1">
										<Badge variant={coverageVariant(verdict)}>
											{coverageLabel(verdict)}
										</Badge>
										{#if role.unreviewed}
											<Badge
												variant="outline"
												class="border-yellow-600/50 text-yellow-600 dark:border-yellow-600"
												>{m.Fcaf_not_reviewed()}</Badge
											>
										{/if}
										{#if runBadge}
											<Badge variant={runBadge.variant}
												>{runBadge.label}</Badge
											>
										{/if}
									</div>
								</div>
								{#if headline}
									<p class="text-sm break-words">
										{#if mono && headline.includes(mono)}
											{@const at = headline.indexOf(mono)}
											{headline.slice(0, at)}<span class="font-mono text-xs"
												>{mono}</span
											>{headline.slice(at + mono.length)}
										{:else}
											{headline}
										{/if}
									</p>
								{/if}
								{#if requests.length}
									<div class="space-y-1 text-xs text-muted-foreground">
										<p class="break-words">
											{m.Fcaf_row_requests()}
											{groupFixtures(requests)
												.map((g) => `${g.scenario} ×${g.count}`)
												.join(' · ')}
										</p>
										<details>
											<summary class="cursor-pointer">
												{m.Fcaf_row_show_requests({
													count: requests.length
												})}
											</summary>
											<ul class="mt-1 font-mono break-all">
												{#each requests as id (id)}
													<li>{shortFixture(id)}</li>
												{/each}
											</ul>
										</details>
									</div>
								{/if}
								{#if pipeline && role.run}
									<p class="text-xs text-muted-foreground">
										{m.Fcaf_verdict_pipeline()} ·
										<a
											href={role.run.run_url}
											target="_blank"
											rel="noreferrer"
											class="text-primary hover:underline"
										>
											{m.Fcaf_run_see()}
										</a>
										{#if role.result && role.result !== role.verdict}
											<span class="ml-1">
												{m.Fcaf_row_agent_judged({
													verdict: coverageLabel(
														role.result
													).toLowerCase()
												})}
											</span>
										{/if}
									</p>
								{:else if role.verdict_source === 'authoring'}
									<p class="text-xs text-muted-foreground">
										{#if verdict === 'incomplete' && role.result}
											{m.Fcaf_verdict_not_verified_named({
												verdict: coverageLabel(role.result)
											})}
										{:else}
											{m.Fcaf_verdict_not_verified()}
										{/if}
									</p>
								{/if}
								{#if role.note}
									{@const expanded = expandedNotes[role.role] ?? false}
									<div class="text-xs">
										<p class="font-medium">{m.Review_agent_note()}:</p>
										<p
											class={[
												'break-words whitespace-pre-line',
												!expanded && 'line-clamp-3'
											]}
										>
											{role.note}
										</p>
										{#if role.note.length > 200 || role.note.split('\n').length > 3}
											<Button
												variant="link"
												size="sm"
												class="h-auto p-0 text-xs"
												onclick={() =>
													(expandedNotes[role.role] = !expanded)}
											>
												{expanded ? m.Show_less() : m.Show_more()}
											</Button>
										{/if}
									</div>
								{/if}
								{#if role.summary}
									<details class="text-xs text-muted-foreground">
										<summary class="cursor-pointer">
											{m.Fcaf_row_what_it_checks()}
										</summary>
										<p class="mt-1">{role.summary}</p>
									</details>
								{/if}
								{#if verdict === 'stale'}
									<p class="text-xs text-muted-foreground">
										{m.Fcaf_coverage_stale_hint()}
									</p>
								{/if}
								{#if role.unreviewed && isOwner}
									<div class="flex flex-wrap justify-end gap-2 pt-1">
										<Button
											variant="outline"
											size="sm"
											disabled={reviewing !== ''}
											onclick={() => review(role, keepFcafAction)}
										>
											{m.Fcaf_keep_action()}
										</Button>
										{#if role.discard_blocked}
											<p class="text-xs text-muted-foreground">
												{m.Fcaf_discard_blocked()}
											</p>
										{:else}
											<Button
												variant="destructive"
												size="sm"
												disabled={reviewing !== ''}
												onclick={() => discard(role)}
											>
												{role.discard_restores
													? m.Fcaf_discard_restore_action()
													: m.Fcaf_discard_action()}
											</Button>
										{/if}
									</div>
									{#if reviewErrors[role.role]}
										<p class="text-sm text-destructive" role="alert">
											{reviewErrors[role.role]}
										</p>
									{/if}
								{/if}
							</li>
						{/each}
					</ul>
				</div>
			{/if}
		{:catch error}
			<p class="text-sm text-destructive" role="alert">{error.message}</p>
		{/await}
	{/snippet}
</Sheet>
