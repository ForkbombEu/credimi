<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { Result } from 'true-myth/result';

	import { ListChecksIcon } from '@lucide/svelte';
	import { confirm } from '$lib/utils';
	import { type ApiFailure } from '$lib/utils/api-failure';

	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Button from '@/components/ui-custom/button.svelte';
	import Sheet from '@/components/ui-custom/sheet.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import { m } from '@/i18n';
	import { verifyUserRole } from '@/organizations';

	import {
		discardFcafAction,
		getFcafCoverage,
		keepFcafAction,
		type FcafActionReviewResult,
		type FcafCoverage,
		type FcafRoleCoverage
	} from './api';
	import { walletPath } from './builds';
	import FcafCoverageRoles from './fcaf-coverage-roles.svelte';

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
		{#await coverage}
			<div class="flex items-center justify-center gap-2 py-6">
				<Spinner size={16} />
				<T class="text-muted-foreground">{m.Loading()}</T>
			</div>
		{:then result}
			{#if result}
				<FcafCoverageRoles
					coverage={result}
					{wallet}
					{walletOwner}
					{isOwner}
					{reviewing}
					{reviewErrors}
					onKeep={(role) => review(role, keepFcafAction)}
					onDiscard={discard}
				/>
			{/if}
		{:catch error}
			<p class="text-sm text-destructive" role="alert">{error.message}</p>
		{/await}
	{/snippet}
</Sheet>
