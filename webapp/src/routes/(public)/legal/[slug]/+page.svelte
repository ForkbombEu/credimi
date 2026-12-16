<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import Button from '@/components/ui-custom/button.svelte';

	import type { PageProps } from './$types';

	let { data }: PageProps = $props();
</script>

<article class="legal-page grow bg-secondary print:bg-transparent" lang="en">
	<div class="mx-auto max-w-6xl px-4 py-8 md:px-8 md:py-12 print:p-0">
		<header class="mb-6 flex flex-wrap items-center justify-between gap-4">
			<h1 class="text-3xl font-bold text-primary md:text-4xl">{data.seo.title}</h1>
			<Button variant="outline" class="print:hidden" onclick={() => window.print()}>
				Print or save as PDF
			</Button>
		</header>

		<div
			class="grid items-start gap-4 lg:grid-cols-[18rem_minmax(0,1fr)] lg:gap-10 print:block"
		>
			<nav
				aria-label="On this page"
				class="sticky top-0 z-10 min-w-0 bg-secondary py-2 lg:top-6 print:hidden"
			>
				<p class="mb-2 hidden font-bold text-primary lg:block">On this page:</p>
				<ul class="flex gap-2 overflow-auto text-sm lg:block lg:max-h-[calc(100dvh-6rem)]">
					{#each data.headings as heading (heading.id)}
						<li class="shrink-0">
							<a
								href="#{heading.id}"
								class="block rounded-sm px-2 py-2 text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary max-lg:max-w-64 max-lg:bg-card"
							>
								{heading.text}
							</a>
						</li>
					{/each}
				</ul>
			</nav>

			<div
				class="prose max-w-none min-w-0 rounded-lg border bg-card p-5 wrap-anywhere md:p-8 print:border-0 print:p-0 prose-headings:text-primary prose-a:text-primary prose-code:before:content-none prose-code:after:content-none"
			>
				<!-- eslint-disable-next-line svelte/no-at-html-tags -- Bundled, repository-authored Markdown only. -->
				{@html data.html}
			</div>
		</div>
	</div>
</article>

<style>
	.prose :global([id]) {
		scroll-margin-top: 6rem;
	}

	.prose :global([id] > a) {
		font-weight: inherit;
		text-decoration: none;
	}

	.prose :global([id] > a:hover) {
		text-decoration: underline;
	}

	@media screen {
		.prose :global(table) {
			min-width: 36rem;
		}
	}

	@media print {
		:global(div:has(> main > .legal-page) > :not(main)) {
			display: none;
		}

		:global(div:has(> main > .legal-page)),
		:global(main:has(> .legal-page)) {
			display: block;
			min-height: 0;
		}

		.prose :global(.overflow-x-auto) {
			overflow: visible;
		}

		.prose :global(:is(h2, h3, h4)) {
			break-after: avoid;
		}

		.prose :global(tr) {
			break-inside: avoid;
		}
	}
</style>
