<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { ListChecksIcon } from '@lucide/svelte';

	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Button from '@/components/ui-custom/button.svelte';
	import Sheet from '@/components/ui-custom/sheet.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import { m } from '@/i18n';
	import { verifyUserRole } from '@/organizations';

	import { getFcafCoverage, type FcafCoverage } from './api';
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

	function loadCoverage(): Promise<FcafCoverage> {
		return getFcafCoverage(walletPath(walletOwner, wallet)).then((res) => {
			if (res.isErr) throw new Error(res.error.message);
			return res.value;
		});
	}

	$effect(() => {
		if (!open) return;
		coverage = loadCoverage();
		isOwner = undefined;
		verifyUserRole(organization.id, ['owner'])
			.then((res) => (isOwner = res.hasRole))
			.catch(() => (isOwner = false));
	});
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
				<FcafCoverageRoles coverage={result} {wallet} {walletOwner} {isOwner} />
			{/if}
		{:catch error}
			<p class="text-sm text-destructive" role="alert">{error.message}</p>
		{/await}
	{/snippet}
</Sheet>
