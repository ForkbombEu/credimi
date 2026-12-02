<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import Alert from '@/components/ui-custom/alert.svelte';
	import FailureText from '@/components/ui-custom/failure-text.svelte';
	import { m } from '@/i18n';

	import type { RunStepFailure } from './types';

	//

	type Props = {
		steps: RunStepFailure[];
	};

	let { steps }: Props = $props();
</script>

<Alert variant="destructive" class="mt-2 block border border-destructive p-3!">
	<p class="font-bold">
		{steps.length === 1 ? m.Run_failed_step() : m.Run_failed_steps({ count: steps.length })}
	</p>
	<ul class="mt-2 space-y-3">
		{#each steps as step, index (index)}
			<li class="space-y-1 text-sm" data-testid="run-failed-step">
				<p class="font-mono font-medium break-all">{step.step_id}</p>
				<p class="break-words">{step.cause}</p>
				{#if step.failed_command}
					<p class="break-words">
						{m.Run_failed_stopped_at()}
						<span class="font-mono">{step.failed_command}</span>
					</p>
				{/if}
				{#if step.output_tail}
					<details>
						<summary class="cursor-pointer">{m.Run_failed_show_output()}</summary>
						<FailureText class="mt-1 font-mono! text-xs!"
							>{step.output_tail}</FailureText
						>
					</details>
				{/if}
				<p class="text-xs text-muted-foreground">{step.code}</p>
			</li>
		{/each}
	</ul>
</Alert>
