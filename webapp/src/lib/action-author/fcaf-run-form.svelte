<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { DeviceRecord } from '$lib/pipeline/device/types';

	import { PlayIcon } from '@lucide/svelte';
	import { Pipeline } from '$lib';

	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Button from '@/components/ui-custom/button.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import { m } from '@/i18n';

	import {
		listBuilds,
		runFcafPipeline,
		type BuildOption,
		type FcafPipelineRun,
		type FcafRerunScenario
	} from './api';
	import {
		buildLabel,
		buildsForPlatform,
		preferredDevice,
		walletBuilds,
		walletPath
	} from './builds';
	import { fcafDeviceRecords, pipelineRunLink, queueStatusLabel } from './fcaf';

	//

	type Props = {
		wallet: Pick<WalletsResponse, 'canonified_name'>;
		/** The wallet's organization, whose path names the wallet's builds. */
		walletOwner: Pick<OrganizationsResponse, 'canonified_name'>;
		rerunScenarios: FcafRerunScenario[];
		rerunActions: string[];
	};

	let { wallet, walletOwner, rerunScenarios, rerunActions }: Props = $props();
	const inlineActionLimit = 5;

	type Options = { builds: BuildOption[]; devices: DeviceRecord[] };

	let expanded = $state<'full' | 'rerun'>();
	let options = $state<Promise<Options>>();
	let selectedDevice = $state<string>();
	let selectedBuild = $state('');
	let running = $state(false);
	let runError = $state('');
	let started = $state<FcafPipelineRun>();

	// A slower earlier load (after a quick close and reopen) must not overwrite the selection.
	let loadId = 0;

	async function loadOptions(): Promise<Options> {
		const id = ++loadId;
		const [devices, builds] = await Promise.all([Pipeline.Device.fetchRecords(), listBuilds()]);
		if (devices.isErr) throw new Error(devices.error.message);
		if (builds.isErr) throw new Error(builds.error.message);
		const records = fcafDeviceRecords(devices.value);
		const androidBuilds = buildsForPlatform(
			walletBuilds(builds.value, walletPath(walletOwner, wallet)),
			'android'
		);
		if (id === loadId) {
			selectedDevice = preferredDevice(records)?.path;
			selectedBuild = androidBuilds[0]?.identifier ?? '';
		}
		return { builds: androidBuilds, devices: records };
	}

	function toggle(scope: 'full' | 'rerun') {
		if (expanded === scope) {
			expanded = undefined;
			return;
		}
		expanded = scope;
		runError = '';
		started = undefined;
		options = loadOptions();
	}

	async function run() {
		if (!selectedDevice || !selectedBuild || running) return;
		running = true;
		runError = '';
		const scenarios =
			expanded === 'rerun' ? rerunScenarios.map((scenario) => scenario.file) : undefined;
		const res = await runFcafPipeline(selectedBuild, selectedDevice, scenarios);
		running = false;
		if (res.isErr) {
			runError = res.error.message;
			return;
		}
		started = res.value;
	}
</script>

{#snippet actionList(actions: string[], label: string)}
	{#snippet names()}
		<ul class="max-h-36 space-y-1 overflow-y-auto font-mono text-xs wrap-anywhere">
			{#each actions as action (action)}
				<li>{action}</li>
			{/each}
		</ul>
	{/snippet}
	{#if actions.length > inlineActionLimit}
		<details class="space-y-2">
			<summary class="cursor-pointer text-xs font-medium">{label} ({actions.length})</summary>
			{@render names()}
		</details>
	{:else}
		<p class="text-xs font-medium">{label} ({actions.length})</p>
		{@render names()}
	{/if}
{/snippet}

<div class="space-y-3">
	<div class="flex flex-wrap gap-2">
		<Button
			variant="outline"
			size="sm"
			onclick={() => toggle('full')}
			aria-expanded={expanded === 'full'}
			disabled={running}
		>
			<PlayIcon />
			{m.Fcaf_run_validation()}
		</Button>
		{#if rerunScenarios.length}
			<Button
				variant="secondary"
				size="sm"
				class="h-auto whitespace-normal"
				onclick={() => toggle('rerun')}
				aria-expanded={expanded === 'rerun'}
				disabled={running}
			>
				{m.Fcaf_validate_updated_actions()}
			</Button>
		{/if}
	</div>

	{#if expanded}
		<div class="space-y-3 rounded-md border p-3 text-sm">
			{#if expanded === 'rerun'}
				<p class="text-xs text-muted-foreground">{m.Fcaf_updated_actions_description()}</p>
				{@render actionList(rerunActions, m.Actions())}
			{:else}
				<p class="text-xs text-muted-foreground">{m.Fcaf_run_validation_description()}</p>
			{/if}

			{#await options}
				<div class="flex items-center justify-center gap-2 py-4">
					<Spinner size={16} />
					<T class="text-muted-foreground">{m.Loading()}</T>
				</div>
			{:then opts}
				{#if opts}
					{@const records = opts.devices}
					{#if opts.builds.length === 0}
						<T class="text-sm text-muted-foreground">{m.Fcaf_run_no_build()}</T>
					{:else if records.length === 0}
						<T class="text-sm text-muted-foreground">{m.Fcaf_run_no_device()}</T>
					{:else}
						<div class="max-h-[40dvh] overflow-auto">
							<Pipeline.Device.SelectList
								presentation="run"
								foundDevices={records}
								catalogLoading={false}
								{selectedDevice}
								onSelect={(record) => (selectedDevice = record.path)}
							/>
						</div>

						<label class="block space-y-1">
							<span class="font-medium">{m.Version()}</span>
							<select
								bind:value={selectedBuild}
								class="h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
							>
								{#each opts.builds as build (build.identifier)}
									<option value={build.identifier}>{buildLabel(build)}</option>
								{/each}
							</select>
						</label>

						{#if runError}
							<p class="text-destructive" role="alert">{runError}</p>
						{/if}

						<div class="flex justify-end">
							<Button
								size="sm"
								onclick={run}
								disabled={!selectedDevice || !selectedBuild || running}
							>
								{#if running}
									<Spinner size={14} />
								{/if}
								{m.Fcaf_run_start()}
							</Button>
						</div>

						{#if started}
							<div class="space-y-2 border-t pt-3" role="status">
								<p>
									{m.Fcaf_run_queued({
										count: started.test_count,
										status: queueStatusLabel(started.status)
									})}
								</p>
								<a
									href={pipelineRunLink(started)}
									target="_blank"
									rel="noreferrer"
									class="text-primary hover:underline"
								>
									{m.Fcaf_run_see()}
								</a>
								{#if started.skipped.length}
									{@const missing = [
										...new Set(
											started.skipped.flatMap((item) => item.missing_roles)
										)
									]}
									{@render actionList(missing, m.Fcaf_skipped_actions())}
								{/if}
							</div>
						{/if}
					{/if}
				{/if}
			{:catch error}
				<p class="text-destructive" role="alert">{error.message}</p>
			{/await}
		</div>
	{/if}
</div>
