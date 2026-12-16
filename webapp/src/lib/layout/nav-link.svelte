<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { page } from '$app/state';

	import type { LinkWithIcon } from '@/components/types';
	import type { GenericRecord } from '@/utils/types';

	import Button from '@/components/ui-custom/button.svelte';
	import IconComponent from '@/components/ui-custom/icon.svelte';
	import { Badge } from '@/components/ui/badge';
	import { deLocalizeUrl } from '@/i18n';

	interface Props {
		link: LinkWithIcon;
		variant?: 'desktop' | 'mobile';
		badge?: string;
	}

	const { link, variant = 'desktop', badge }: Props = $props();
	const { href, title, icon, ...rest } = $derived(link);
	const current = $derived(deLocalizeUrl(page.url).pathname === href ? 'page' : undefined);
</script>

{#if variant === 'desktop'}
	<Button
		class="group aria-[current=page]:underline"
		variant="link"
		{href}
		aria-current={current}
		{...rest as GenericRecord}
	>
		{#if icon}
			<IconComponent src={icon} />
		{/if}
		{title}
		{@render badgeSnippet()}
	</Button>
{:else}
	<Button
		variant="ghost"
		{href}
		aria-current={current}
		class="group w-full justify-start text-left text-primary aria-[current=page]:underline"
		{...rest as GenericRecord}
	>
		{#if icon}
			<IconComponent src={icon} />
		{/if}
		{title}
		{@render badgeSnippet()}
	</Button>
{/if}

{#snippet badgeSnippet()}
	{#if badge}
		<Badge
			variant="outline"
			class="border-primary text-xs text-primary group-hover:no-underline"
		>
			{badge}
		</Badge>
	{/if}
{/snippet}
