<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { ContentPage } from '$lib/content/types';

	import { resolve } from '$app/paths';

	const { articles }: { articles: Pick<ContentPage, 'slug' | 'attributes'>[] } = $props();
</script>

<ul class={['grid gap-6 md:grid-cols-2', articles.length > 2 && 'lg:grid-cols-3']} lang="en">
	{#each articles as { slug, attributes } (slug)}
		<li>
			<a
				href={resolve('/(public)/pages/[...slug]', { slug })}
				class="group flex h-full flex-col overflow-hidden rounded-[10px] border border-border bg-card transition-colors duration-150 hover:border-primary"
			>
				{#if attributes.socialCard}
					<img
						src={attributes.socialCard}
						alt=""
						width="1200"
						height="630"
						loading="lazy"
						class="w-full"
					/>
				{/if}
				<div class="space-y-3 p-6">
					<time
						class="font-mono text-sm text-muted-foreground"
						datetime={attributes.date.toISOString()}
					>
						{attributes.date.toLocaleDateString('en-GB', { timeZone: 'UTC' })}
					</time>
					<h3
						class="text-xl leading-snug font-bold text-balance text-primary underline-offset-4 group-hover:underline"
					>
						{attributes.title}
					</h3>
					<p class="leading-relaxed text-pretty text-slate-700">
						{attributes.description}
					</p>
				</div>
			</a>
		</li>
	{/each}
</ul>
