<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import {
		ArrowUpRight,
		CheckIcon,
		CircleAlertIcon,
		CopyIcon,
		InfoIcon,
		XIcon
	} from '@lucide/svelte';
	import { page } from '$app/state';
	import ClaudeBillingCard from '$lib/claude-billing/claude-billing-card.svelte';
	import PublishedStatus from '$lib/layout/published-status.svelte';

	import type { OrganizationsFormData } from '@/pocketbase/types';
	import type { KeyOf } from '@/utils/types';

	import { CollectionForm } from '@/collections-components/index.js';
	import Alert from '@/components/ui-custom/alert.svelte';
	import Button from '@/components/ui-custom/button.svelte';
	import CopyButton from '@/components/ui-custom/copyButton.svelte';
	import IconButton from '@/components/ui-custom/iconButton.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import Tooltip from '@/components/ui-custom/tooltip.svelte';
	import { SubmitButton } from '@/forms';
	import { m } from '@/i18n/index.js';

	import { setDashboardNavbar } from '../+layout@.svelte';

	//

	let { data } = $props();
	let { organization, isOrganizationNotEdited, isPublic } = $derived(data);

	setDashboardNavbar({
		title: m.Organization(),
		right: navbarRight
	});

	//

	let updateLocked = $state(true);

	const publishLabel = $derived(
		isPublic ? m.organization_is_public() : m.organization_is_not_public()
	);
	const publishReason = $derived(
		isPublic ? m.organization_is_public_reason() : m.organization_is_not_public_reason()
	);

	/**
	 * The server-managed Claude link fields. The cast stays valid before and after the
	 * generated types list them.
	 */
	const claudeLinkFields = [
		'claude_user_profile_id',
		'claude_connection_id',
		'claude_link_status',
		'claude_linked_by',
		'claude_linked_at',
		'claude_link_error',
		'claude_daily_tokens'
	] as string[] as KeyOf<OrganizationsFormData>[];

	/** The result of a Claude link, when Claude redirected the owner back here. */
	const claudeLink = $derived(page.url.searchParams.get('claude_link'));
	const claudeLinkError = $derived.by(() => {
		switch (page.url.searchParams.get('reason')) {
			case 'denied':
				return m.Claude_link_denied();
			case 'expired':
				return m.Claude_link_expired();
			case 'already_linked_elsewhere':
				return m.Claude_link_already_linked_elsewhere();
			case 'invalid_callback':
				return m.Claude_link_invalid_callback();
			default:
				return m.Claude_link_anthropic_error();
		}
	});
</script>

{#snippet navbarRight()}
	<div class="flex items-center gap-2">
		<CopyButton textToCopy={organization.canonified_name} icon={CopyIcon}></CopyButton>

		<div class="flex items-center gap-1 pl-2">
			<PublishedStatus item={{ published: isPublic }} privateDisplay="warning" />
			<p class="text-sm font-medium">{publishLabel}</p>
			<Tooltip contentClass="max-w-xs">
				{#snippet child({ props })}
					<IconButton icon={InfoIcon} {...props} variant="ghost" size="xs" />
				{/snippet}
				{#snippet content()}
					<p>{publishReason}</p>
				{/snippet}
			</Tooltip>
		</div>

		{#if isPublic}
			<Button variant="outline" href="/organizations/{organization.canonified_name}">
				{m.Page_preview()}
				<ArrowUpRight />
			</Button>
		{/if}
	</div>
{/snippet}

{#if isOrganizationNotEdited}
	<Alert variant="info" icon={InfoIcon}>
		<T>
			{m.Edit_your_organization_information_to_better_represent_your_services_and_products_on_the_hub()}
		</T>
	</Alert>
{/if}

{#if claudeLink === 'linked'}
	<Alert variant="success" icon={CheckIcon} class="mb-4">
		<T>{m.Claude_link_linked()}</T>
	</Alert>
{:else if claudeLink === 'error'}
	<Alert variant="destructive" icon={CircleAlertIcon} class="mb-4">
		<T>{claudeLinkError}</T>
	</Alert>
{/if}

{#key organization}
	<CollectionForm
		collection="organizations"
		initialData={organization}
		recordId={organization.id}
		onSuccess={(org) => {
			organization = org;
		}}
		fieldsOptions={{
			exclude: ['canonified_name', 'max_pipelines_in_queue', ...claudeLinkFields]
		}}
	>
		{#snippet submitButton()}
			<!-- Hack to hide default button -->
		{/snippet}

		{#snippet children({ formState, form })}
			{@const isNameChanged = formState.current.name !== organization?.name}
			{@const isSubmitDisabled = isNameChanged && updateLocked}

			{#if isNameChanged}
				<Alert variant="warning" class="space-y-2">
					<T class="font-bold">{m.Warning()}:</T>
					<T>{m.Change_Organization_Name()}</T>
					<T>
						{m.Rename_organization_warning()}
					</T>
					<div class="flex justify-end gap-2">
						<Button variant="outline" onclick={() => (updateLocked = false)}>
							<CheckIcon />
							{m.Continue()}
						</Button>
						<Button variant="outline" onclick={() => form.reset()}>
							<XIcon />
							{m.Cancel()}
						</Button>
					</div>
				</Alert>
			{/if}

			<div class="flex justify-end">
				<SubmitButton disabled={isSubmitDisabled}>
					{m.Update_organization_page()}
				</SubmitButton>
			</div>
		{/snippet}
	</CollectionForm>
{/key}

<ClaudeBillingCard {organization} />

<!-- 
{#if !showOrganizationForm}
	<div class="mb-6 flex items-center justify-between">
		<T tag="h3">{m.Page_preview()}</T>
		<Button onclick={() => (showOrganizationForm = true)}>
			<Pencil />
			{m.Edit_organization_info()}
		</Button>
	</div>
	<PageCard contentClass="!p-2">
		<div class="overflow-hidden rounded-lg border">
			<OrganizationPageDemo organization={organization!} {hubItems} isPreview />
		</div>
	</PageCard>
{:else}
	<div class="mb-6 flex items-center justify-between">
		<T tag="h3">{m.Update_your_organization_page()}</T>

		<Button onclick={() => (showOrganizationForm = false)}>
			<Undo />
			{m.Back()}
		</Button>
	</div>

	<PageCard>
		<CollectionForm
			collection="organizations"
			beforeSubmit={handleBeforeSubmit}
			onSuccess={() => {
				invalidateAll();
				showOrganizationForm = false;
			}}
			initialData={organization}
			recordId={organization?.id}
			fieldsOptions={{
				exclude: ['canonified_name']
			}}
		>
			{#snippet submitButtonContent()}
				{m.Update_organization_page()}
			{/snippet}
		</CollectionForm>
	</PageCard>
{/if}
-->
