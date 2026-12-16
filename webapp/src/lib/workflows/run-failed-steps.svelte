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
		/** All failed steps of the run; steps may list only the first of them. */
		total?: number;
	};

	let { steps, total }: Props = $props();

	let count = $derived(total ?? steps.length);
</script>

<!-- One line by default, so the run's Temporal timeline stays in view; the steps are one
     click away, in a bounded list with its own scrollbar. -->
<Alert variant="destructive" class="mt-2 block border border-destructive p-3!">
	<details>
		<summary class="cursor-pointer text-sm">
			<span class="font-bold">
				{count === 1 ? m.Run_failed_step() : m.Run_failed_steps({ count })}
			</span>
			{m.Run_failed_show_steps()}
		</summary>
		{#if count > steps.length}
			<p class="mt-2 text-xs">
				{m.Run_failed_steps_shown({ shown: steps.length, total: count })}
			</p>
		{/if}
		<ul class="mt-2 max-h-72 space-y-1 overflow-y-auto pr-2">
			{#each steps as step, index (index)}
				<li class="text-sm" data-testid="run-failed-step">
					<p class="break-words">
						<span class="font-mono font-medium break-all">{step.step_id}</span>
						·
						{#if step.failed_command}
							{m.Run_failed_stopped_at()}
							<span class="font-mono">{step.failed_command}</span>
						{:else}
							{step.cause}
						{/if}
					</p>
					{#if step.output_tail}
						<details class="ml-4">
							<summary class="cursor-pointer text-xs"
								>{m.Run_failed_show_output()}</summary
							>
							<FailureText class="mt-1 font-mono! text-xs!"
								>{step.output_tail}</FailureText
							>
						</details>
					{/if}
				</li>
			{/each}
		</ul>
	</details>
</Alert>
