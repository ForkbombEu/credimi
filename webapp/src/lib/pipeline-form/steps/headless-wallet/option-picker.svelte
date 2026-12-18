<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<!--
Picks one of a few fixed values with the item cards the other step cards use:
every value stays listed, and the chosen one is marked.
-->
<script lang="ts" generics="V extends string">
	import { CheckIcon } from '@lucide/svelte';
	import { ItemCard, WithLabel } from '$pipeline-form/steps/_partials/index.js';

	type Props = {
		label: string;
		items: { value: V; label: string }[];
		value: V;
		/** No value chosen yet: nothing is marked until one is clicked. */
		pending?: boolean;
		required?: boolean;
		optional?: boolean;
	};

	let {
		label,
		items,
		value = $bindable(),
		pending = $bindable(false),
		required = false,
		optional = false
	}: Props = $props();
</script>

<WithLabel {label} {required} {optional}>
	<div class="space-y-2">
		{#each items as item (item.value)}
			{@const selected = !pending && item.value === value}
			<ItemCard
				title={item.label}
				class={selected ? 'border-primary bg-primary/5' : undefined}
				hideArrow={selected}
				onClick={() => {
					value = item.value;
					pending = false;
				}}
			>
				{#snippet right()}
					{#if selected}
						<CheckIcon class="size-4 shrink-0 text-primary" />
					{/if}
				{/snippet}
			</ItemCard>
		{/each}
	</div>
</WithLabel>
