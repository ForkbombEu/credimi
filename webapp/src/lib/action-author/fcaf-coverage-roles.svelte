<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Alert from '@/components/ui-custom/alert.svelte';
	import { Badge } from '@/components/ui/badge';
	import { m } from '@/i18n';

	import type { FcafCoverage, FcafRunStep } from './api';

	import {
		roleRunStatusLabel,
		runDateTime,
		runStepFacts,
		runSummaryCounts,
		stateBadge,
		stateHeadline,
		stateLabel,
		stateReason
	} from './fcaf';
	import FcafRoleNote from './fcaf-role-note.svelte';
	import FcafRunForm from './fcaf-run-form.svelte';

	//

	type Props = {
		/** The wallet's FCAF coverage: what each role's action can do, never test results. */
		coverage: FcafCoverage;
		wallet: WalletsResponse;
		walletOwner: Pick<OrganizationsResponse, 'canonified_name'>;
		/** Whether the caller owns their organization; undefined until known. */
		isOwner: boolean | undefined;
	};

	let { coverage, wallet, walletOwner, isOwner }: Props = $props();

	// Keep the first occurrence in run order. Steps merge only when their fixture, status, facts
	// (command or reason, wallet) and tests all match.
	function groupSteps(steps: FcafRunStep[]) {
		const groups: {
			step: FcafRunStep;
			facts: ReturnType<typeof runStepFacts>;
			count: number;
		}[] = [];
		for (const step of steps) {
			const facts = runStepFacts(step);
			const group = groups.find(
				(other) =>
					other.step.fixture_id === step.fixture_id &&
					other.step.status === step.status &&
					other.facts.action === facts.action &&
					other.facts.wallet === facts.wallet &&
					other.step.test_ids.length === step.test_ids.length &&
					other.step.test_ids.every((id, i) => id === step.test_ids[i])
			);
			if (group) group.count++;
			else groups.push({ step, facts, count: 1 });
		}
		return groups;
	}
</script>

{#snippet tests(label: string, ids: string[])}
	<details class="mt-1 text-muted-foreground">
		<summary class="cursor-pointer">{label}</summary>
		<ul
			class="mt-1 max-h-40 space-y-1 overflow-y-auto pl-4 text-xs wrap-anywhere text-foreground"
		>
			{#each ids as id (id)}<li><code class="font-mono">{id}</code></li>{/each}
		</ul>
	</details>
{/snippet}

<div class="space-y-3 text-sm">
	{#each coverage.warnings as warning (warning)}
		<Alert variant="warning">
			<p class="break-words">{warning}</p>
		</Alert>
	{/each}

	<div class="space-y-1">
		<p class="font-medium" data-testid="fcaf-state-headline">
			{stateHeadline(coverage.state_counts)}
		</p>
		{#if coverage.run_summary}
			<p class="text-xs text-muted-foreground" data-testid="fcaf-last-run">
				{#if coverage.run_summary.subset}
					{m.Fcaf_last_rerun({ date: runDateTime(coverage.run_summary.created) })}
				{:else}
					{m.Fcaf_last_full_run({ date: runDateTime(coverage.run_summary.created) })}
				{/if}
				· {runSummaryCounts(coverage.run_summary)}
				{#if coverage.run_url}
					·
					<a
						href={coverage.run_url}
						target="_blank"
						rel="noreferrer"
						class="text-primary hover:underline"
					>
						{m.Fcaf_open_report()}
					</a>
				{/if}
			</p>
		{/if}
	</div>

	{#if isOwner}
		<FcafRunForm
			{wallet}
			{walletOwner}
			rerunActions={coverage.rerun_actions}
			rerunScenarios={coverage.rerun_scenarios}
		/>
	{:else if isOwner === false}
		<p class="text-xs text-muted-foreground">{m.Fcaf_run_owners_only()}</p>
	{/if}

	<ul class="space-y-2">
		{#each coverage.roles as role (role.role)}
			{@const badge = stateBadge(role.state)}
			{@const related = coverage.role_test_ids[role.role]}
			<li
				class="space-y-1 rounded-md border p-3"
				data-testid="fcaf-role"
				data-state={role.state}
			>
				<div class="flex items-center justify-between gap-2">
					<span class="font-mono text-xs wrap-anywhere">{role.role}</span>
					<div class="flex shrink-0 flex-wrap justify-end gap-1">
						<Badge variant={badge.variant} class={badge.class}>
							{stateLabel(role.state)}
						</Badge>
						{#if role.status === 'edited'}
							<Badge variant="outline" data-testid="fcaf-role-edited">
								{m.Fcaf_edited_by_hand()}
							</Badge>
						{/if}
					</div>
				</div>
				<p class="text-sm break-words">{stateReason(role)}</p>
				{#if role.problems.length > 0}
					<p class="text-xs font-medium">{m.Fcaf_code_problems()}</p>
					<ul class="space-y-1 pl-4" data-testid="fcaf-role-problems">
						{#each role.problems as problem (problem)}
							<li class="text-xs break-words">{problem}</li>
						{/each}
					</ul>
				{/if}
				{#if role.run}
					{@const run = role.run}
					{#snippet runDetails()}
						<p
							class="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground"
							data-testid="fcaf-role-run"
						>
							<time class="font-mono" datetime={run.run_date}
								>{runDateTime(run.run_date)}</time
							>
							{#if run.run_url}
								<a
									href={run.run_url}
									target="_blank"
									rel="noreferrer"
									class="text-primary hover:underline"
								>
									{m.Fcaf_see_the_run()}
								</a>
							{/if}
						</p>
						{#if run.steps.length}
							<ul
								class="my-2 divide-y border-y text-xs"
								data-testid="fcaf-role-steps"
							>
								{#each groupSteps(run.steps) as { step, facts, count }, i (i)}
									<li class="space-y-2 py-3 wrap-anywhere">
										<p data-testid="fcaf-step-scenario">
											{step.scenario} · {step.fixture_id.split('#')[1]}
										</p>
										<dl
											class="grid grid-cols-[minmax(0,5rem)_1fr] gap-x-2 gap-y-1.5"
										>
											<dt class="text-muted-foreground">
												{step.status === 'failing'
													? m.Fcaf_failed_at()
													: m.Fcaf_not_run()}
											</dt>
											<dd
												class:font-mono={step.status === 'failing' &&
													!!step.failed_command}
											>
												{facts.action}{#if count > 1}
													<span
														class="ms-2 font-sans font-medium whitespace-nowrap text-muted-foreground"
														>×{count}</span
													>{/if}
											</dd>
											{#if facts.wallet}
												<dt class="text-muted-foreground">{m.Wallet()}</dt>
												<dd>{facts.wallet}</dd>
											{/if}
										</dl>
										{#if step.test_ids.length}{@render tests(
												m.Fcaf_step_tests({ count: step.test_ids.length }),
												step.test_ids
											)}{/if}
									</li>
								{/each}
							</ul>
						{/if}
					{/snippet}
					{#if role.state === 'not_run'}
						<details class="text-xs">
							<summary class="cursor-pointer text-muted-foreground"
								>{m.Fcaf_previous_run()} · {roleRunStatusLabel(run.status)}</summary
							>
							<div class="mt-2">{@render runDetails()}</div>
						</details>
					{:else}
						{@render runDetails()}
					{/if}
				{/if}
				{#if role.note}
					<details class="text-xs text-muted-foreground">
						<summary class="cursor-pointer">{m.Fcaf_agent_notes()}</summary>
						<div class="mt-1">
							<FcafRoleNote note={role.note} />
						</div>
					</details>
				{/if}
				{#if role.summary || related?.length}
					<details class="text-xs text-muted-foreground">
						<summary class="cursor-pointer">{m.Fcaf_row_what_it_checks()}</summary>
						{#if role.summary}<p class="mt-1">{role.summary}</p>{/if}
						{#if related?.length}
							{@render tests(
								`${m.Fcaf_related_tests()} (${related.length})`,
								related
							)}
						{/if}
					</details>
				{/if}
			</li>
		{/each}
	</ul>
</div>
