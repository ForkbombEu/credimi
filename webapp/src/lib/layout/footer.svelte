<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { version } from '$app/environment';
	import { resolve } from '$app/paths';
	import { onMount } from 'svelte';

	import { AppLogo } from '@/brand';
	import Button from '@/components/ui-custom/button.svelte';
	import { m } from '@/i18n';
	import LanguageSelect from '@/i18n/languageSelect.svelte';
	import { currentUser } from '@/pocketbase';

	import type { ServiceStatus } from './service-status';

	import { extras } from './topbar-links';

	// Same-origin: the Uptime Kuma API sends no CORS headers, so /status.json reads it server-side.
	let status = $state<ServiceStatus>('unknown');
	onMount(() => {
		const controller = new AbortController();
		let timer: ReturnType<typeof setTimeout>;

		async function refresh() {
			const next: ServiceStatus = await fetch('/status.json', {
				cache: 'no-cache',
				signal: AbortSignal.any([controller.signal, AbortSignal.timeout(10_000)])
			})
				.then((response) => (response.ok ? response.json() : 'unknown'))
				.catch(() => 'unknown');
			if (controller.signal.aborted) return;
			status = next;
			timer = setTimeout(refresh, 60_000);
		}

		void refresh();
		return () => {
			controller.abort();
			clearTimeout(timer);
		};
	});

	const linkClass = 'inline-flex items-center gap-3 py-1 underline-offset-4 hover:underline';
	const sectionClass =
		'flex flex-col items-start gap-1 underline-offset-4 [&_a]:py-1 [&_a:hover]:underline';
	const headingClass = 'mb-2 text-lg font-bold text-primary';
</script>

<nav aria-label={m.navigation()} class="border-t bg-muted">
	<div class="mx-auto grid max-w-site gap-10 px-4 py-12 md:grid-cols-3 md:px-8 md:py-16">
		<div class="space-y-8">
			<section class={sectionClass}>
				<h2 class={headingClass}>{m.Platform()}</h2>
				<a href={resolve('/pages/why-credimi')}>Why Credimi</a>
				<a href={resolve('/hub')}>{m.Hub()}</a>
				<a href={resolve('/scoreboard')}>{m.Scoreboard()}</a>
				<a href={resolve('/organizations')}>{m.Organizations()}</a>
			</section>
			<section class={sectionClass}>
				<h2 class={headingClass}>{m.Company()}</h2>
				<a href="https://forkbomb.solutions/about-us/">{m.about_credimi()}</a>
				<a href="mailto:credimi@forkbomb.eu">{m.contact_us()}</a>
				<a href="https://github.com/forkbombeu/credimi">GitHub</a>
				<a href={resolve('/news')}>{m.News()}</a>
			</section>
		</div>
		<div class="space-y-8">
			<section class={sectionClass}>
				<h2 class={headingClass}>{m.tag_resources()}</h2>
				<a href="https://docs.credimi.io/">{m.Documentation()}</a>
				<a href="https://docs.credimi.io/API/index.html">{m.api_documentation()}</a>
			</section>
			<section class={sectionClass}>
				<h2 class={headingClass}>{m.nav_guides()}</h2>
				<a href={resolve('/pages/eudiw-conformance')}>EUDIW conformance</a>
				<a href={resolve('/pages/fcaf-conformance')}>FCAF conformance</a>
				<a href={resolve('/pages/eudi-wallet-testing')}>EUDI wallet testing</a>
				<a href={resolve('/pages/eudi-wallet-interoperability-testing')}
					>EUDI interoperability testing</a
				>
				<a href={resolve('/pages/openid4vc-conformance')}>OpenID4VCI and OpenID4VP</a>
				<a href={resolve('/pages/eudi-atlas')}>EUDI Atlas</a>
				<a href={resolve('/pages/guides')}>All guides ↗</a>
			</section>
		</div>
		<section id="extras">
			<h2 class="mb-3 text-lg font-bold text-primary">{m.Extras()}</h2>
			<ul class="space-y-2">
				{#each extras as tool (tool.href)}
					<li>
						<a
							class={linkClass}
							href={tool.href}
							target="_blank"
							rel="external noopener noreferrer"
						>
							<span
								class="grid size-8 shrink-0 place-items-center rounded-sm text-primary {tool.iconClass}"
							>
								<tool.icon class="size-5" strokeWidth={1.5} aria-hidden="true" />
							</span>
							{tool.title()}
						</a>
					</li>
				{/each}
			</ul>
		</section>
	</div>
</nav>

<footer class="bg-primary text-primary-foreground">
	<div class="mx-auto max-w-site px-4 md:px-8">
		<div class="flex flex-wrap items-center justify-between gap-6 py-8">
			<div class="space-y-3">
				<div class="flex items-center gap-3">
					<AppLogo version="full" />
					<span class="font-mono text-sm text-primary-foreground/75">{version}</span>
				</div>
				<p class="max-w-prose text-sm text-primary-foreground/85">{m.footer_tagline()}</p>
			</div>
			<div class="flex flex-wrap items-center gap-3">
				<LanguageSelect />
				{#if !$currentUser}
					<Button variant="ghost" class="border" href="/login">{m.Login()}</Button>
				{/if}
			</div>
		</div>
		<div
			class="flex flex-wrap items-center justify-between gap-x-8 gap-y-3 border-t border-primary-foreground/25 py-5 text-sm"
		>
			<a
				href="https://forkbomb.solutions/"
				class="flex items-center gap-3 underline-offset-4 hover:underline"
			>
				<small>{m.Proudly_developed_by()}</small>
				<img
					src="/logos/forkbomb_logo_white.svg"
					width="92"
					height="32"
					alt="Forkbomb BV"
				/>
			</a>
			<div class="flex flex-wrap gap-x-6 gap-y-2">
				<a class={linkClass} href={resolve('/legal/privacy-policy')}>{m.legal_privacy()}</a>
				<a class={linkClass} href={resolve('/legal/terms-and-conditions')}
					>{m.terms_and_conditions()}</a
				>
			</div>
			<a
				href="https://status.credimi.io/"
				class="flex items-center gap-2 underline-offset-4 hover:underline"
			>
				<span
					class={[
						'size-2 rounded-full',
						{ up: 'bg-green-400', degraded: 'bg-amber-400', unknown: 'bg-slate-400' }[
							status
						]
					]}
					aria-hidden="true"
				></span>
				{{
					up: m.status_operational(),
					degraded: m.status_degraded(),
					unknown: m.status_unknown()
				}[status]}
			</a>
		</div>
	</div>
</footer>
