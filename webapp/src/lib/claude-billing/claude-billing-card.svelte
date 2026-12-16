<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import PublishedStatus from '$lib/layout/published-status.svelte';
	import { confirm } from '$lib/utils';
	import { formatExecutionDate } from '$lib/workflows/format-execution-time';
	import { onMount } from 'svelte';

	import type { OrganizationsResponse } from '@/pocketbase/types';

	import Button from '@/components/ui-custom/button.svelte';
	import SectionTitle from '@/components/ui-custom/sectionTitle.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import { m } from '@/i18n';
	import { verifyUserRole } from '@/organizations';

	import { getClaudeBilling, linkClaude, unlinkClaude, type ClaudeBilling } from './api';

	//

	type Props = {
		/** The caller's organization: only its owners link and unlink it. */
		organization: Pick<OrganizationsResponse, 'id'>;
	};

	let { organization }: Props = $props();

	/** The link state; undefined while loading, null when Claude billing is off on this Credimi. */
	let billing = $state<ClaudeBilling | null>();
	let loadError = $state('');
	/** Whether the caller owns their organization; undefined until known. */
	let isOwner = $state<boolean>();
	let busy = $state(false);
	/** Whether the link request is in flight; it shows the Link button's spinner. */
	let linking = $state(false);
	let actionError = $state('');

	async function load() {
		const res = await getClaudeBilling();
		if (res.isErr) {
			if (res.error.status === 404 && res.error.reason === 'not_enabled') billing = null;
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
		billing = res.value;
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
	<section class="mt-12 space-y-4" aria-label={m.Claude_billing()}>
		<SectionTitle
			title={m.Claude_billing()}
			tag="h3"
			description={m.Claude_billing_description()}
		>
			{#snippet right()}
				{#if isOwner && billing?.linked}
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
			<PublishedStatus item={{ published: billing.linked }} privateDisplay="muted" />
			{#if !billing.linked}
				{m.Claude_billing_not_linked()}
			{:else if billing.linked_by_name}
				{m.Claude_billing_linked_by({
					name: billing.linked_by_name,
					date: formatExecutionDate(billing.linked_at) ?? ''
				})}
			{:else}
				{m.Claude_link_linked()}
			{/if}
		</div>

		{#if actionError}
			<p class="text-sm text-destructive" role="alert">{actionError}</p>
		{/if}

		{#if isOwner === false}
			<p class="text-sm text-muted-foreground">{m.Claude_billing_member_note()}</p>
		{/if}
	</section>
{/if}
