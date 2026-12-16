<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { ChevronDown, Menu } from '@lucide/svelte';
	import { onNavigate } from '$app/navigation';

	import type { LinkWithIcon } from '@/components/types';

	import { AppLogo } from '@/brand';
	import Button from '@/components/ui-custom/button.svelte';
	import Icon from '@/components/ui-custom/icon.svelte';
	import * as Sheet from '@/components/ui/sheet';
	import { m } from '@/i18n';

	import NavExtrasList from './nav-extras-list.svelte';
	import NavLink from './nav-link.svelte';

	interface Props {
		items: LinkWithIcon[];
	}

	const { items }: Props = $props();

	let open = $state(false);

	onNavigate(() => {
		open = false;
	});
</script>

<Sheet.Root bind:open>
	<Sheet.Trigger>
		{#snippet child({ props })}
			<Button variant="ghost" size="icon" class="lg:hidden" aria-label={m.Menu()} {...props}>
				<Icon src={Menu} />
			</Button>
		{/snippet}
	</Sheet.Trigger>

	<Sheet.Content side="right" class="w-full max-w-sm overflow-y-auto p-4">
		<Sheet.Header class="border-b pb-4">
			<Sheet.Title>
				<AppLogo />
			</Sheet.Title>
		</Sheet.Header>

		<div class="mt-6 flex flex-col space-y-2">
			{#each items as item (item.href)}
				<NavLink
					link={item}
					variant="mobile"
					badge={item.href?.endsWith('/my/tests/new') ? m.Beta() : undefined}
				/>
			{/each}
			<details class="group">
				<summary
					class="flex cursor-pointer items-center justify-between rounded-sm px-4 py-2 text-sm font-medium text-primary hover:bg-muted"
				>
					{m.Extras()}
					<ChevronDown class="size-4 transition-transform group-open:rotate-180" />
				</summary>
				<NavExtrasList onclick={() => (open = false)} />
			</details>
		</div>
	</Sheet.Content>
</Sheet.Root>
