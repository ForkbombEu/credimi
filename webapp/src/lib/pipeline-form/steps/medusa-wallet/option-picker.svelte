<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<!--
Picks one of a few fixed values the way the other step cards pick records:
a list of item cards, then the chosen one with a button to choose again.
-->
<script lang="ts" generics="V extends string">
	import { ItemCard, WithLabel } from '$pipeline-form/steps/_partials/index.js';

	type Props = {
		label: string;
		items: { value: V; label: string }[];
		value: V;
		/** Shows the list until a value is chosen. */
		open?: boolean;
		required?: boolean;
		optional?: boolean;
	};

	let {
		label,
		items,
		value = $bindable(),
		open = $bindable(false),
		required = false,
		optional = false
	}: Props = $props();

	const chosen = $derived(items.find((item) => item.value === value));
</script>

<WithLabel {label} {required} {optional}>
	{#if open || !chosen}
		<div class="space-y-2">
			{#each items as item (item.value)}
				<ItemCard
					title={item.label}
					onClick={() => {
						value = item.value;
						open = false;
					}}
				/>
			{/each}
		</div>
	{:else}
		<ItemCard title={chosen.label} onDiscard={() => (open = true)} />
	{/if}
</WithLabel>
