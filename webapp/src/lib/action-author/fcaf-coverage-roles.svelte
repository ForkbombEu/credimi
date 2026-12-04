<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Alert from '@/components/ui-custom/alert.svelte';
	import Button from '@/components/ui-custom/button.svelte';
	import { Badge } from '@/components/ui/badge';
	import { m } from '@/i18n';

	import type { FcafCoverage, FcafRoleCoverage } from './api';

	import {
		affectedScenarios,
		brokenScenarios,
		readinessBadge,
		readinessHeadline,
		readinessLabel,
		readinessReason,
		runDateTime,
		runSummaryCounts,
		shortFixture,
		sortByReadiness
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
		/** The role whose unreviewed action is being kept or discarded, empty when none. */
		reviewing: string;
		/** Why keeping or discarding a role's action failed, per role. */
		reviewErrors: Record<string, string>;
		onKeep: (role: FcafRoleCoverage) => void;
		onDiscard: (role: FcafRoleCoverage) => void;
	};

	let {
		coverage,
		wallet,
		walletOwner,
		isOwner,
		reviewing,
		reviewErrors,
		onKeep,
		onDiscard
	}: Props = $props();

	const scenarios = $derived(affectedScenarios(coverage.roles));
	const unreviewed = $derived(coverage.roles.filter((r) => r.unreviewed).length);
	const roles = $derived(sortByReadiness(coverage.roles));
</script>

<div class="space-y-3 text-sm">
	{#each coverage.warnings as warning (warning)}
		<Alert variant="warning">
			<p class="break-words">{warning}</p>
		</Alert>
	{/each}

	<div class="space-y-1">
		<p class="font-medium" data-testid="fcaf-readiness-headline">
			{readinessHeadline(coverage.readiness_counts, coverage.roles.length)}
		</p>
		{#if coverage.run_summary}
			<p class="text-xs text-muted-foreground" data-testid="fcaf-last-run">
				{m.Fcaf_last_pipeline_run({ date: runDateTime(coverage.run_summary.created) })}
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
		{#if unreviewed > 0}
			<p class="text-xs text-muted-foreground">
				{m.Fcaf_coverage_unreviewed({ count: unreviewed })}
			</p>
		{/if}
	</div>

	{#if isOwner}
		<FcafRunForm {wallet} {walletOwner} />
	{:else if isOwner === false}
		<p class="text-xs text-muted-foreground">{m.Fcaf_run_owners_only()}</p>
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
			<FcafRunForm {wallet} {walletOwner} {scenarios} label={m.Fcaf_rerun_scenarios()} />
		</div>
	{/if}

	<ul class="space-y-2">
		{#each roles as role (role.role)}
			{@const badge = readinessBadge(role.readiness)}
			{@const reason = readinessReason(role)}
			{@const command = role.readiness_detail.failed_command}
			{@const where = brokenScenarios(role)}
			<li
				class="space-y-1 rounded-md border p-3"
				data-testid="fcaf-role"
				data-readiness={role.readiness}
			>
				<div class="flex items-center justify-between gap-2">
					<span class="truncate font-mono text-xs">{role.role}</span>
					<div class="flex shrink-0 flex-wrap justify-end gap-1">
						<Badge variant={badge.variant} class={badge.class}>
							{readinessLabel(role.readiness)}
						</Badge>
						{#if role.unreviewed}
							<Badge
								variant="outline"
								class="border-yellow-600/50 text-yellow-600 dark:border-yellow-600"
								>{m.Fcaf_not_reviewed()}</Badge
							>
						{/if}
					</div>
				</div>
				<p class="text-sm break-words">
					{#if role.readiness === 'broken' && command && reason.includes(command)}
						{@const at = reason.indexOf(command)}
						{reason.slice(0, at)}<span class="font-mono text-xs">{command}</span
						>{reason.slice(at + command.length)}
					{:else}
						{reason}
					{/if}
				</p>
				{#if where}
					<p class="text-xs break-words text-muted-foreground">{where}</p>
				{/if}
				{#if (role.readiness === 'broken' || role.readiness === 'cannot_judge') && role.readiness_detail.run_url}
					<a
						href={role.readiness_detail.run_url}
						target="_blank"
						rel="noreferrer"
						class="text-xs text-primary hover:underline"
					>
						{role.readiness === 'broken'
							? m.Fcaf_see_where_stopped()
							: m.Fcaf_see_the_run()}
					</a>
				{/if}
				{#if role.readiness_detail.notes}
					<details class="text-xs text-muted-foreground">
						<summary class="cursor-pointer">{m.Fcaf_agent_notes()}</summary>
						<div class="mt-1">
							<FcafRoleNote note={role.readiness_detail.notes} />
						</div>
					</details>
				{/if}
				{#if role.summary}
					<details class="text-xs text-muted-foreground">
						<summary class="cursor-pointer">{m.Fcaf_row_what_it_checks()}</summary>
						<p class="mt-1">{role.summary}</p>
					</details>
				{/if}
				{#if role.unreviewed && isOwner}
					<div class="flex flex-wrap justify-end gap-2 pt-1">
						<Button
							variant="outline"
							size="sm"
							disabled={reviewing !== ''}
							onclick={() => onKeep(role)}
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
								onclick={() => onDiscard(role)}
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
