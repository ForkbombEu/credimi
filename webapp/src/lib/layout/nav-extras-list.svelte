<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import { ArrowUpRight } from '@lucide/svelte';

	import { extraGroups } from './topbar-links';

	const { onclick }: { onclick?: () => void } = $props();
</script>

<div class="grid gap-y-6 py-4 lg:grid-cols-2 lg:py-8 xl:grid-cols-4" data-testid="extras-menu">
	{#each extraGroups as group (group.label)}
		<section class="px-2 lg:px-6 lg:even:border-l xl:not-first:border-l">
			<h2 class="mb-2 text-base font-medium tracking-tight text-foreground/75">
				{group.label()}
			</h2>
			<ul class="divide-y lg:divide-y-0">
				{#each group.tools as tool (tool.href)}
					<li>
						<a
							href={tool.href}
							target="_blank"
							rel="external noopener noreferrer"
							{onclick}
							class="-mx-2 flex items-start gap-3 rounded-sm px-2 py-4 text-primary transition-colors hover:bg-muted focus-visible:bg-muted focus-visible:outline-2"
						>
							<span
								class="grid size-11 shrink-0 place-items-center rounded-lg {tool.iconClass}"
							>
								<tool.icon class="size-7" strokeWidth={1.5} aria-hidden="true" />
							</span>
							<span class="flex-1">
								<span
									class="flex items-start justify-between gap-1 font-semibold text-balance"
								>
									{tool.title()}
									<ArrowUpRight class="mt-1 size-4 shrink-0" aria-hidden="true" />
								</span>
								<span class="mt-1 block text-sm text-pretty text-muted-foreground"
									>{tool.description()}</span
								>
							</span>
						</a>
					</li>
				{/each}
			</ul>
		</section>
	{/each}
</div>
