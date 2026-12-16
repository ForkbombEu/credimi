<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { ChevronDown, LayoutDashboardIcon } from '@lucide/svelte';
	import { resolve } from '$app/paths';
	import { NavigationMenu } from 'bits-ui';
	import { fromStore } from 'svelte/store';

	import type { LinkWithIcon } from '@/components/types';

	import { appName } from '@/brand';
	import BaseTopbar from '@/components/layout/topbar.svelte';
	import Button from '@/components/ui-custom/button.svelte';
	import { featureFlags, Features, type FeatureFlags } from '@/features';
	import { localizeHref, m } from '@/i18n';
	import { currentUser } from '@/pocketbase';

	import NavExtrasList from './nav-extras-list.svelte';
	import NavLink from './nav-link.svelte';
	import MobileNav from './nav-mobile.svelte';
	import UserNav from './userNav.svelte';

	//

	const featureFlagsState = fromStore(featureFlags);
	const currentUserState = fromStore(currentUser);
	const fallbackFeatureFlags = Object.fromEntries(
		Object.keys(Features).map((key) => [key, false])
	) as FeatureFlags;

	function getFlags(): FeatureFlags {
		return featureFlagsState.current ?? fallbackFeatureFlags;
	}

	const demo = $derived(getFlags().DEMO);

	const leftItems = [
		{ href: '/hub', title: m.Hub() },
		{ href: '/scoreboard', title: m.Scoreboard() },
		{ href: '/pages/guides', title: m.nav_guides() },
		{ href: '/news', title: m.News() }
	];

	const rightItems: LinkWithIcon[] = $derived.by(() => {
		const { DEMO, AUTH } = getFlags();
		const user = currentUserState.current;

		const items: LinkWithIcon[] = [
			{
				href: 'https://docs.credimi.io/manual/',
				title: m.Help(),
				target: '_blank'
			}
		];

		if (!DEMO && AUTH && user) {
			items.push({
				href: '/my',
				title: m.Go_to_Dashboard(),
				icon: LayoutDashboardIcon
			});
		}

		return items;
	});

	const allItems = $derived([...leftItems, ...rightItems]);
	let openMenu = $state('');
</script>

{#if openMenu}
	<div class="pointer-events-none fixed inset-0 z-40 hidden bg-background/85 lg:block"></div>
{/if}

<BaseTopbar class="relative border-none bg-card {openMenu ? 'lg:z-50' : ''}">
	{#snippet left()}
		<div class="flex min-w-0 items-center gap-12">
			<a
				href={demo ? '#waitlist' : resolve(localizeHref('/') as '/')}
				class="flex h-14 items-center text-xl font-bold tracking-tight text-primary sm:ml-2 sm:text-2xl"
			>
				<img src="/logos/credimi_logo.svg" width="44" height="44" alt="" />
				{appName}
			</a>

			<div class="hidden items-center gap-1 lg:flex">
				{#each leftItems as item (item)}
					<NavLink link={item} variant="desktop" />
				{/each}
				<NavigationMenu.Root aria-label={m.Extras()} bind:value={openMenu}>
					<NavigationMenu.List>
						<NavigationMenu.Item>
							<NavigationMenu.Trigger
								class="group relative flex h-9 cursor-pointer items-center gap-1 rounded-sm px-4 text-sm font-medium text-primary hover:bg-muted focus-visible:outline-2 data-[state=open]:bg-secondary data-[state=open]:after:absolute data-[state=open]:after:inset-x-0 data-[state=open]:after:top-full data-[state=open]:after:h-5"
							>
								{m.Extras()}
								<ChevronDown
									class="size-4 transition-transform group-data-[state=open]:rotate-180"
								/>
							</NavigationMenu.Trigger>
							<NavigationMenu.Content
								class="mx-auto max-h-[80dvh] max-w-site overflow-y-auto rounded-xl bg-popover shadow-xl shadow-primary/20"
							>
								<NavExtrasList onclick={() => (openMenu = '')} />
							</NavigationMenu.Content>
						</NavigationMenu.Item>
					</NavigationMenu.List>
					<NavigationMenu.Viewport
						class="absolute inset-x-0 top-full px-6 pt-4 xl:px-8"
					/>
				</NavigationMenu.Root>
			</div>
		</div>
	{/snippet}

	{#snippet right()}
		<div class="flex items-center gap-2">
			<div class="hidden lg:flex">
				{#each rightItems as item (item)}
					<NavLink link={item} variant="desktop" />
				{/each}
			</div>

			{#if currentUserState.current}
				<UserNav />
			{:else}
				<Button href={demo ? '#waitlist' : '/login'}>
					{m.Log_in()}
				</Button>
			{/if}

			<div class="lg:hidden">
				<MobileNav items={allItems} />
			</div>
		</div>
	{/snippet}
</BaseTopbar>
