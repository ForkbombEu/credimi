<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import Button from '@/components/ui-custom/button.svelte';
	import { m } from '@/i18n';

	//

	type Props = {
		/** The agent's note on the role. */
		note: string;
	};

	let { note }: Props = $props();

	let paragraph = $state<HTMLParagraphElement>();
	let expanded = $state(false);
	/** Whether the clamped note hides some of its lines. */
	let overflows = $state(false);

	// Measures again when the note, the expansion or the paragraph's size changes.
	$effect(() => {
		const el = paragraph;
		if (!el || !note) return;
		const update = () => {
			if (!expanded) overflows = el.scrollHeight > el.clientHeight;
		};
		update();
		const observer = new ResizeObserver(update);
		observer.observe(el);
		return () => observer.disconnect();
	});
</script>

<div class="text-xs">
	<p class="font-medium">{m.Review_agent_note()}:</p>
	<p
		bind:this={paragraph}
		class={['break-words whitespace-pre-line', !expanded && 'line-clamp-3']}
	>
		{note}
	</p>
	{#if overflows || expanded}
		<Button
			variant="link"
			size="sm"
			class="h-auto p-0 text-xs"
			onclick={() => (expanded = !expanded)}
		>
			{expanded ? m.Show_less() : m.Show_more()}
		</Button>
	{/if}
</div>
