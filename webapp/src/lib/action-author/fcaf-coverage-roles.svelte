<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Alert from '@/components/ui-custom/alert.svelte';
	import { Badge } from '@/components/ui/badge';
	import { m } from '@/i18n';

	import type { FcafCoverage } from './api';

	import {
		runDateTime,
		runStepLine,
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
</script>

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
		<FcafRunForm {wallet} {walletOwner} />
	{:else if isOwner === false}
		<p class="text-xs text-muted-foreground">{m.Fcaf_run_owners_only()}</p>
	{/if}

	{#if coverage.rerun_scenarios.length && isOwner}
		<div class="space-y-2 rounded-md border p-3">
			<p class="font-medium">{m.Fcaf_rerun_affected()}</p>
			<p class="text-xs text-muted-foreground">
				{m.Fcaf_rerun_affected_description()}
			</p>
			<p class="text-xs break-words">
				{coverage.rerun_scenarios.map((s) => s.name).join(' · ')}
			</p>
			<FcafRunForm
				{wallet}
				{walletOwner}
				scenarios={coverage.rerun_scenarios.map((s) => s.file)}
				label={m.Fcaf_rerun_scenarios()}
			/>
		</div>
	{/if}

	<ul class="space-y-2">
		{#each coverage.roles as role (role.role)}
			{@const badge = stateBadge(role.state)}
			<li
				class="space-y-1 rounded-md border p-3"
				data-testid="fcaf-role"
				data-state={role.state}
			>
				<div class="flex items-center justify-between gap-2">
					<span class="truncate font-mono text-xs">{role.role}</span>
					<div class="flex shrink-0 flex-wrap justify-end gap-1">
						<Badge variant={badge.variant} class={badge.class}>
							{stateLabel(role.state)}
						</Badge>
					</div>
				</div>
				<p class="text-sm break-words">{stateReason(role)}</p>
				{#if role.run}
					<p class="text-xs text-muted-foreground" data-testid="fcaf-role-run">
						{m.Fcaf_pipeline_of({ date: runDateTime(role.run.run_date) })}
						{#if role.run.run_url}
							·
							<a
								href={role.run.run_url}
								target="_blank"
								rel="noreferrer"
								class="text-primary hover:underline"
							>
								{m.Fcaf_see_the_run()}
							</a>
						{/if}
					</p>
					{#if role.run.steps.length}
						<ul class="space-y-0.5 text-xs break-words" data-testid="fcaf-role-steps">
							{#each role.run.steps as step, i (i)}
								{@const line = runStepLine(step)}
								{@const command =
									step.status === 'failing' ? step.failed_command : ''}
								{@const at = command ? line.indexOf(command) : -1}
								<li>
									{step.scenario}:
									<span class="text-muted-foreground">
										{#if command && at >= 0}
											{line.slice(0, at)}<span class="font-mono"
												>{command}</span
											>{line.slice(at + command.length)}
										{:else}
											{line}
										{/if}
									</span>
								</li>
							{/each}
						</ul>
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
				{#if role.summary}
					<details class="text-xs text-muted-foreground">
						<summary class="cursor-pointer">{m.Fcaf_row_what_it_checks()}</summary>
						<p class="mt-1">{role.summary}</p>
					</details>
				{/if}
			</li>
		{/each}
	</ul>
</div>
