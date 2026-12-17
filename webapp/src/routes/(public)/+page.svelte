<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { resolve } from '$app/paths';
	import {
		credentialIssuersAndCredentialsSection,
		entities,
		verifiersAndUseCaseVerificationsSection
	} from '$lib/global/index.js';
	import { HubItemCard } from '$lib/hub';
	import EditorialNews from '$lib/layout/editorial-news.svelte';
	import RoleTile from '$lib/layout/marketing/role-tile.svelte';
	import { extras } from '$lib/layout/topbar-links';

	import Button from '@/components/ui-custom/button.svelte';
	import * as Tabs from '@/components/ui/tabs/index.js';
	import { m } from '@/i18n';

	import ScoreboardSection from './_partials/scoreboard-section.svelte';

	let { data } = $props();
	const { wallets, issuers, verifiers, scoreboard, news } = $derived(data);

	const container = 'mx-auto max-w-site px-4 md:px-8';
	const h2 =
		'text-[clamp(1.75rem,3.2vw,2.75rem)] leading-[1.1] font-bold tracking-[-0.025em] text-balance';
	const textLink =
		'font-semibold text-primary underline decoration-primary/40 underline-offset-4 transition-colors duration-150 ease-out hover:decoration-current';

	const hubWallets = `${resolve('/hub')}?tab=${entities.wallets.slug}`;

	const heroPoints = [
		{ title: m.home_hero_wallet_title(), text: m.home_hero_wallet_text() },
		{ title: m.home_hero_interop_title(), text: m.home_hero_interop_text() },
		{ title: m.home_hero_publish_title(), text: m.home_hero_publish_text() },
		{ title: m.home_hero_partners_title(), text: m.home_hero_partners_text() }
	];

	// Real Credimi screens; the Hub capture is the public Wallets tab.
	const previews = [
		{
			value: 'run',
			label: m.home_preview_run_tab(),
			caption: m.home_preview_run_caption(),
			src: '/screens/wallet-run.webp',
			width: 767,
			height: 412,
			alt: m.home_preview_run_alt()
		},
		{
			value: 'fcaf',
			label: m.home_preview_fcaf_tab(),
			caption: m.home_preview_fcaf_caption(),
			src: '/screens/fcaf-results.webp',
			width: 844,
			height: 466,
			alt: m.home_preview_fcaf_alt()
		},
		{
			value: 'hub',
			label: m.home_preview_hub_tab(),
			caption: m.home_preview_hub_caption(),
			src: '/screens/hub-wallets.webp',
			width: 1363,
			height: 936,
			alt: m.home_preview_hub_alt(),
			href: hubWallets
		}
	];
	let preview = $state(previews[0].value);
	const caption = $derived(previews.find((p) => p.value === preview)?.caption);

	const report =
		'https://credimi.io/api/files/pipeline_results/chdyauinravnda5/fcaf_assessment_301ybn7ozw.pdf';

	// Real screens of completed runs on credimi.io.
	const automation = [
		{
			src: '/screens/fcaf-report.webp',
			width: 1400,
			height: 1167,
			alt: m.home_automation_conformance_alt(),
			title: m.home_automation_conformance_title(),
			text: m.home_automation_conformance_text(),
			link: { href: report, label: m.home_automation_conformance_link() }
		},
		{
			src: '/screens/pipeline-builder.webp',
			width: 1600,
			height: 1000,
			alt: m.home_automation_interop_alt(),
			title: m.home_automation_interop_title(),
			text: m.home_automation_interop_text(),
			link: {
				href: resolve('/(public)/hub/[...path]', {
					path: 'pipelines/filippo-s-organization/capture-wallet-metadata-issue-and-verification-of-credential-ios'
				}),
				label: m.home_automation_interop_link()
			}
		},
		{
			src: '/screens/device-run.webp',
			width: 1000,
			height: 1093,
			alt: m.home_automation_mobile_alt(),
			title: m.home_automation_mobile_title(),
			text: m.home_automation_mobile_text()
		},
		{
			src: '/screens/run-timeline.webp',
			width: 1600,
			height: 1000,
			alt: m.home_automation_failure_alt(),
			title: m.home_automation_failure_title(),
			text: m.home_automation_failure_text()
		}
	];

	// `tab` is the /hub tab that lists the whole collection.
	const rows = $derived([
		{
			role: entities.credential_issuers,
			tab: credentialIssuersAndCredentialsSection.slug,
			list: issuers
		},
		{
			role: entities.verifiers,
			tab: verifiersAndUseCaseVerificationsSection.slug,
			list: verifiers
		},
		{ role: entities.wallets, tab: entities.wallets.slug, list: wallets }
	]);

	const moreSections = [entities.custom_checks, entities.pipelines, entities.conformance_checks];

	/** An Extras tool of the shared navigation, so the homepage keeps its icon, color and target. */
	function extra(href: string) {
		const tool = extras.find((t) => t.href === href);
		if (!tool) throw new Error(`unknown Extras tool: ${href}`);
		return tool;
	}

	const featuredExtras = [
		{
			tool: extra('https://headless-wallet.credimi.io/'),
			title: m.home_extra_wallet_title(),
			text: m.home_extra_wallet_text(),
			link: m.home_extra_wallet_link()
		},
		{
			tool: extra('https://capture-issuer-verifier.credimi.io/'),
			title: m.home_extra_offer_title(),
			text: m.home_extra_offer_text(),
			link: m.home_extra_offer_link()
		},
		{
			tool: extra('https://tsl.credimi.io/'),
			title: m.home_extra_revocation_title(),
			text: m.home_extra_revocation_text(),
			link: m.home_extra_revocation_link()
		}
	];
	const atlas = extra('https://atlas.credimi.io/');

	// Guide pages are written in English only.
	const guides = [
		{
			href: '/pages/eudiw-conformance',
			title: 'EUDIW conformance: certification, FCAF and how to prepare',
			text: 'What the certification rules require and where FCAF stands today.'
		},
		{
			href: '/pages/fcaf-conformance',
			title: 'FCAF conformance testing for EUDI wallets',
			text: 'Run the FCAF test cases on real devices, with hashed evidence.'
		},
		{
			href: '/pages/eudi-wallet-interoperability-testing',
			title: 'EUDI wallet interoperability testing',
			text: 'Find out which wallets, issuers and verifiers work together.'
		}
	];
</script>

<a
	href="https://www.etsi.org/membership/"
	class="bg-secondary text-primary underline-offset-4 hover:underline"
>
	<div
		class="{container} flex flex-wrap items-baseline justify-center gap-x-5 gap-y-1 py-3 text-center text-sm"
	>
		<span class="font-semibold">{m.News()}</span>
		<span>{m.home_etsi_announcement()}</span>
		<span class="font-medium underline">{m.home_etsi_membership()} ↗</span>
	</div>
</a>

<section class="fold-motif bg-primary text-primary-foreground" aria-labelledby="hero-title">
	<div class="{container} relative py-12 md:py-16">
		<h1
			id="hero-title"
			class="text-[clamp(2.5rem,6vw,4.65rem)] leading-[1.05] font-bold tracking-[-0.045em] text-balance"
		>
			{m.home_hero_title()}
		</h1>
		<p class="mt-4 max-w-[68rem] text-lg text-pretty text-primary-foreground/90 md:text-xl">
			{m.home_hero_lead()}
		</p>
		<div class="mt-8 grid items-center gap-8 lg:mt-10 lg:grid-cols-2 lg:gap-14">
			<div>
				<ul class="grid gap-3 leading-relaxed text-primary-foreground/85">
					{#each heroPoints as point (point.title)}
						<li
							class="relative pl-5 before:absolute before:top-[0.66em] before:left-0.5 before:size-1.5 before:rounded-full before:bg-primary-foreground/60"
						>
							<strong class="font-bold text-primary-foreground">{point.title}</strong>
							{point.text}
						</li>
					{/each}
				</ul>
				<div class="mt-6 flex flex-wrap gap-3">
					<Button href="#automation" size="lg" variant="secondary">
						{m.home_action_automation()}
					</Button>
					{#each [{ href: hubWallets, label: m.home_action_wallets() }, { href: '#extras', label: m.home_action_tools() }] as action (action.href)}
						<Button
							href={action.href}
							size="lg"
							variant="outline"
							class="border-primary-foreground/40 bg-transparent text-primary-foreground hover:bg-primary-foreground/10 hover:text-primary-foreground"
						>
							{action.label}
						</Button>
					{/each}
				</div>
			</div>
			<figure
				class="m-0 overflow-hidden rounded-[10px] border border-primary-foreground/25 bg-primary-foreground/5"
				aria-label={m.home_preview_label()}
			>
				<Tabs.Root bind:value={preview} class="gap-0">
					<Tabs.List
						class="grid h-auto w-full grid-cols-3 gap-1 rounded-none border-b border-primary-foreground/20 bg-transparent p-1.5"
						aria-label={m.home_preview_label()}
					>
						{#each previews as item (item.value)}
							<Tabs.Trigger
								value={item.value}
								class="h-auto min-w-0 cursor-pointer px-1 py-2 whitespace-normal text-primary-foreground/85 hover:bg-primary-foreground/10 focus-visible:ring-primary-foreground/60 data-[state=active]:bg-secondary data-[state=active]:text-primary data-[state=active]:shadow-none"
							>
								{item.label}
							</Tabs.Trigger>
						{/each}
					</Tabs.List>
					{#each previews as item, i (item.value)}
						{#snippet image()}
							<img
								src={item.src}
								width={item.width}
								height={item.height}
								alt={item.alt}
								fetchpriority={i === 0 ? 'high' : undefined}
								loading={i === 0 ? undefined : 'lazy'}
								decoding="async"
								class={[
									'size-full object-cover',
									item.href ? 'object-[center_29%]' : 'object-top'
								]}
							/>
						{/snippet}
						<Tabs.Content
							value={item.value}
							class={[
								'aspect-[1.99] overflow-hidden',
								item.value === 'fcaf' ? 'bg-card' : 'bg-primary/40'
							]}
						>
							{#if item.href}
								<a
									href={item.href}
									aria-label={m.home_preview_hub_link()}
									class="block size-full focus-visible:outline-2 focus-visible:-outline-offset-4 focus-visible:outline-primary-foreground"
								>
									{@render image()}
								</a>
							{:else}
								{@render image()}
							{/if}
						</Tabs.Content>
					{/each}
				</Tabs.Root>
				<figcaption class="px-3 py-2 text-sm leading-snug text-primary-foreground/85">
					{caption}
				</figcaption>
			</figure>
		</div>
	</div>
</section>

<section id="automation" class="scroll-mt-4 bg-secondary" aria-labelledby="automation-title">
	<div class="{container} py-16 md:py-20">
		<h2 id="automation-title" class="{h2} text-primary">{m.home_automation_title()}</h2>
		<p class="mt-4 max-w-[48rem] text-lg leading-relaxed text-pretty text-slate-700">
			{m.home_automation_lead()}
		</p>
		<div class="mt-8 grid gap-5 md:grid-cols-2">
			{#each automation as card (card.src)}
				<article class="flex flex-col rounded-[10px] border border-border bg-card">
					<a
						href={card.src}
						class="block rounded-t-[10px] border-b border-border bg-secondary p-3"
					>
						<img
							src={card.src}
							width={card.width}
							height={card.height}
							alt={card.alt}
							loading="lazy"
							decoding="async"
							class="aspect-[1.9] w-full rounded-md object-contain"
						/>
					</a>
					<div class="flex flex-1 flex-col items-start gap-3 p-5">
						<h3 class="text-xl font-bold text-slate-900">{card.title}</h3>
						<p class="leading-relaxed text-pretty text-slate-700">{card.text}</p>
						{#if card.link}
							<a href={card.link.href} class="mt-auto {textLink}">{card.link.label}</a
							>
						{/if}
					</div>
				</article>
			{/each}
		</div>
		<p class="mt-6">
			<a href="#published-results" class={textLink}>{m.home_automation_results_link()}</a>
		</p>
	</div>
</section>

<!-- Hub -->
<section class="bg-background" aria-labelledby="hub-title">
	<div class="{container} py-16 md:py-24">
		<div class="flex flex-wrap items-end justify-between gap-4 border-b border-border pb-4">
			<h2 id="hub-title" class="{h2} text-primary">{m.home_hub_title()}</h2>
			<div class="flex flex-wrap gap-4">
				<a
					href={resolve('/hub')}
					class="font-medium text-primary underline underline-offset-4"
				>
					{m.Explore_Hub()} ↗
				</a>
				<a
					href="https://docs.credimi.io/manual/publish-to-hub/"
					class="font-medium text-primary underline underline-offset-4"
				>
					{m.home_publish_component()}
				</a>
			</div>
		</div>
		<p class="mt-4 max-w-[48rem] text-lg leading-relaxed text-pretty text-slate-700">
			{m.home_hub_lead()}
		</p>
		<div class="mt-10 space-y-10">
			{#each rows as row (row.tab)}
				{#if row.list.items.length}
					<div>
						<div class="flex items-center gap-3">
							<RoleTile role={row.role} size="sm" />
							<h3 class="text-xl font-bold text-slate-900">
								{row.role.labels.plural}
							</h3>
							<span class="font-mono text-sm text-muted-foreground">
								{row.list.totalItems}
							</span>
							<a
								href="{resolve('/hub')}?tab={row.tab}"
								aria-label="{m.home_see_all()} {row.role.labels.plural}"
								class="ml-auto text-sm font-medium text-primary underline underline-offset-4"
							>
								{m.home_see_all()} ↗
							</a>
						</div>
						<div class="mt-4 grid grid-cols-1 gap-4 md:grid-cols-3">
							{#each row.list.items as item (item.id)}
								<HubItemCard {item} />
							{/each}
						</div>
					</div>
				{/if}
			{/each}
		</div>
		<div class="mt-12 flex flex-wrap items-center gap-3">
			<span class="font-semibold text-slate-900">{m.home_also_in_hub()}</span>
			{#each moreSections as section (section.slug)}
				<a
					href="{resolve('/hub')}?tab={section.slug}"
					class="inline-flex items-center gap-2.5 rounded-md border border-border bg-card py-1.5 pr-4 pl-1.5 text-sm font-medium text-slate-900 transition-colors duration-150 ease-out hover:border-primary hover:text-primary"
				>
					<RoleTile role={section} size="sm" />
					{section.labels.plural} ↗
				</a>
			{/each}
		</div>
	</div>
</section>

<!-- Scoreboard -->
<section
	id="published-results"
	class="scroll-mt-4 bg-secondary"
	aria-labelledby="published-results-title"
>
	<div class="{container} py-16 md:py-24">
		<div class="flex flex-wrap items-end justify-between gap-4 border-b border-border pb-4">
			<h2 id="published-results-title" class="{h2} text-primary">
				{m.home_results_title()}
			</h2>
			<a
				href={resolve('/scoreboard')}
				class="font-medium text-primary underline underline-offset-4"
			>
				{m.View_Scoreboard()} ↗
			</a>
		</div>
		<p class="mt-4 max-w-[48rem] text-lg leading-relaxed text-pretty text-slate-700">
			{m.home_scoreboard_lead()}
		</p>
		<div class="mt-8">
			<ScoreboardSection {...scoreboard} />
		</div>
	</div>
</section>

<!-- Extras: featured tools of the shared Extras navigation -->
<section id="extras" class="scroll-mt-4 bg-background" aria-labelledby="extras-title">
	<div class="{container} py-16 md:py-20">
		<h2 id="extras-title" class="{h2} text-primary">{m.home_try_extras()}</h2>
		<div class="mt-8 grid gap-4 md:grid-cols-3">
			{#each featuredExtras as item (item.tool.href)}
				{@const Icon = item.tool.icon}
				<article
					class="flex flex-col items-start rounded-[10px] border border-border bg-card p-5"
				>
					<span
						class="grid size-11 shrink-0 place-items-center rounded-lg text-primary {item
							.tool.iconClass}"
						aria-hidden="true"
					>
						<Icon class="size-7" strokeWidth={1.5} />
					</span>
					<h3 class="mt-3 text-xl font-bold text-slate-900">{item.title}</h3>
					<p class="mt-2 mb-4 leading-relaxed text-pretty text-slate-700">{item.text}</p>
					<a href={item.tool.href} class="mt-auto {textLink}">{item.link}</a>
				</article>
			{/each}
		</div>
		<p class="mt-5 flex items-center gap-3">
			<span
				class="grid size-9 shrink-0 place-items-center rounded-lg text-primary {atlas.iconClass}"
				aria-hidden="true"
			>
				<atlas.icon class="size-5" strokeWidth={1.5} />
			</span>
			<a href={atlas.href} class={textLink}>{m.home_extra_atlas_link()}</a>
		</p>
	</div>
</section>

<section class="bg-secondary">
	<div class="{container} py-16 md:py-24">
		<div
			class="mb-8 flex flex-wrap items-end justify-between gap-4 border-b border-border pb-4"
		>
			<h2 class="{h2} text-primary">{m.home_latest_news()}</h2>
			<a
				href={resolve('/news')}
				class="font-medium text-primary underline underline-offset-4"
			>
				{m.home_see_all()} ↗
			</a>
		</div>
		<EditorialNews articles={news} />
	</div>
</section>

<!-- Guides: the explanations behind the product, for visitors new to FCAF and EUDI conformance -->
<section class="bg-background">
	<div class="{container} py-16 md:py-24">
		<div class="flex flex-wrap items-end justify-between gap-4 border-b border-border pb-4">
			<h2 class="{h2} text-primary">{m.home_guides_title()}</h2>
			<a
				href={resolve('/(public)/pages/[...slug]', { slug: 'guides' })}
				class="font-medium text-primary underline underline-offset-4"
			>
				{m.home_see_all()} ↗
			</a>
		</div>
		<div class="mt-8 grid gap-4 md:grid-cols-3">
			{#each guides as guide (guide.href)}
				<a
					href={resolve('/(public)/pages/[...slug]', {
						slug: guide.href.replace('/pages/', '')
					})}
					class="flex flex-col gap-2 rounded-2xl border border-border bg-card p-6 transition-colors duration-150 hover:border-primary"
				>
					<strong class="flex-1 text-lg leading-snug font-semibold text-slate-900">
						{guide.title}
					</strong>
					<span class="text-slate-700">{guide.text}</span>
				</a>
			{/each}
		</div>
	</div>
</section>
