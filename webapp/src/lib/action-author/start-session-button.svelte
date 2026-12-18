<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { DeviceRecord } from '$lib/pipeline/device/types';

	import { BotIcon, ChevronRightIcon, ChevronsUpDownIcon } from '@lucide/svelte';

	import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

	import Button from '@/components/ui-custom/button.svelte';
	import Dialog from '@/components/ui-custom/dialog.svelte';
	import Spinner from '@/components/ui-custom/spinner.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import { buttonVariants } from '@/components/ui/button/index.js';
	import { Checkbox } from '@/components/ui/checkbox';
	import * as Collapsible from '@/components/ui/collapsible/index.js';
	import * as Command from '@/components/ui/command/index.js';
	import { Label } from '@/components/ui/label';
	import * as Popover from '@/components/ui/popover/index.js';
	import * as RadioGroup from '@/components/ui/radio-group/index.js';
	import * as Select from '@/components/ui/select/index.js';
	import { Textarea } from '@/components/ui/textarea';
	import { cn } from '@/components/ui/utils.js';
	import { goto, m } from '@/i18n';

	import {
		getFcafCoverage,
		listBuilds,
		listDevices,
		startSession,
		type AuthorDevice,
		type AuthoringMode,
		type BuildOption,
		type FcafRoleCoverage
	} from './api';
	import {
		buildLabel,
		buildPlatforms,
		buildsForPlatform,
		preferredDevice,
		toDeviceRecords,
		walletBuilds,
		walletPath
	} from './builds';
	import { fcafGuidance, fixRoleFailedAt, modePlatforms } from './fcaf';

	//

	type Props = {
		wallet: WalletsResponse;
		/** The wallet's organization, whose path names the wallet's builds. */
		walletOwner: OrganizationsResponse;
		/** The caller's organization. */
		organization: OrganizationsResponse;
	};

	let { wallet, walletOwner, organization }: Props = $props();

	type Options = { builds: BuildOption[]; devices: AuthorDevice[] };

	/** What the agent does: chat, write every FCAF action, or fix the FCAF actions that failed. */
	type Choice = 'chat' | 'fcaf' | 'fix';

	let open = $state(false);
	let options = $state<Promise<Options>>();
	let choice = $state<Choice>('chat');
	const mode: AuthoringMode = $derived(choice === 'chat' ? 'chat' : 'fcaf');
	let selectedDevice = $state<AuthorDevice>();
	let selectedBuild = $state('');
	let starting = $state(false);
	let startError = $state('');
	let guidance = $state('');
	let guidanceOpen = $state(false);
	/** How many roles failed in the wallet's last FCAF pipeline; 0 until its coverage loads, or when that fails. */
	let failedCount = $state(0);
	/** The wallet's roles that failed in its last FCAF pipeline. */
	let failedRoles = $state<FcafRoleCoverage[]>([]);
	/** The failed roles the user picked for the fix session, in coverage order. */
	let fixRoles = $state<string[]>([]);
	let fixPickerOpen = $state(false);

	// A slower earlier coverage load must not show the fix choice in another dialog.
	let coverageId = 0;

	async function loadFixable() {
		const id = ++coverageId;
		failedCount = 0;
		failedRoles = [];
		const res = await getFcafCoverage(walletPath(walletOwner, wallet));
		if (id !== coverageId || res.isErr) return;
		failedCount = res.value.state_counts.failed;
		failedRoles = res.value.roles.filter((r) => r.state === 'failed');
	}

	// A slower earlier load (after a quick close and reopen) must not overwrite the selection.
	let loadId = 0;

	async function loadOptions(): Promise<Options> {
		const id = ++loadId;
		const [devices, builds] = await Promise.all([listDevices(), listBuilds()]);
		if (devices.isErr) throw new Error(devices.error.message);
		if (builds.isErr) throw new Error(builds.error.message);
		const opts = {
			builds: walletBuilds(builds.value, walletPath(walletOwner, wallet)),
			devices: devices.value
		};
		// The choice is always chat when the options load.
		if (id === loadId) selectPreferred(opts, 'chat');
		return opts;
	}

	$effect(() => {
		if (!open) return;
		choice = 'chat';
		guidance = '';
		guidanceOpen = false;
		fixRoles = [];
		fixPickerOpen = false;
		void loadFixable();
		options = loadOptions();
		startError = '';
	});

	function setChoice(next: Choice, opts: Options) {
		const previous = mode;
		choice = next;
		fixRoles = [];
		if (mode !== previous) selectPreferred(opts, mode);
	}

	/** Selects the preferred device of the mode's platforms and the first build of its platform. */
	function selectPreferred(opts: Options, next: AuthoringMode) {
		const preferred = preferredDevice(
			toDeviceRecords(opts.devices, modePlatforms(buildPlatforms(opts.builds), next))
		);
		selectedDevice = undefined;
		selectedBuild = '';
		if (preferred) selectDevice(preferred.path, opts);
	}

	function selectDevice(path: string, opts: Options) {
		selectedDevice = opts.devices.find((d) => d.path === path);
		if (!selectedDevice) return;
		selectedBuild =
			buildsForPlatform(opts.builds, selectedDevice.platform)[0]?.identifier ?? '';
	}

	function toggleFixRole(role: string) {
		const picked = fixRoles.includes(role)
			? fixRoles.filter((r) => r !== role)
			: [...fixRoles, role];
		fixRoles = failedRoles.map((r) => r.role).filter((r) => picked.includes(r));
	}

	function deviceUsable(record: DeviceRecord): boolean {
		return record.isOnline && !record.unavailableReason;
	}

	/** Device name · runner name · online status. */
	function deviceLabel(record: DeviceRecord): string {
		return [
			record.name,
			record.runnerName,
			record.isOnline ? m.Device_online() : m.Device_offline()
		]
			.filter(Boolean)
			.join(' · ');
	}

	/** Why the device is unusable; else its description and the runs it waits for. */
	function deviceDetail(record: DeviceRecord): string {
		if (record.unavailableReason) return record.unavailableReason;
		return [
			record.description,
			record.runsAhead ? m.Device_runs_ahead({ count: record.runsAhead }) : ''
		]
			.filter(Boolean)
			.join(' · ');
	}

	async function start() {
		if (!selectedDevice || !selectedBuild || starting) return;
		starting = true;
		startError = '';
		const res = await startSession(
			selectedDevice.path,
			selectedBuild,
			mode,
			choice === 'fix' ? fixRoles : []
		);
		starting = false;
		if (res.isErr) {
			startError = res.error.message;
			return;
		}
		const { session_id, device_id } = res.value;
		if (mode === 'fcaf') {
			try {
				fcafGuidance(session_id).start({ text: guidance.trim() });
			} catch {
				/* storage unavailable: the page sends the default first message */
			}
		}
		open = false;
		await goto(`/my/action-author/${session_id}?device=${encodeURIComponent(device_id)}`);
	}
</script>

<Dialog bind:open title={m.Write_with_the_agent()} contentClass="sm:max-w-xl">
	{#snippet trigger({ props })}
		<Button variant="outline" size="sm" {...props}>
			<BotIcon />
			{m.Write_with_the_agent()}
		</Button>
	{/snippet}

	{#snippet content()}
		{#await options}
			<div class="flex items-center justify-center gap-2 py-6">
				<Spinner size={16} />
				<T class="text-muted-foreground">{m.Loading()}</T>
			</div>
		{:then opts}
			{#if opts}
				{#if opts.builds.length === 0}
					<T class="text-sm text-muted-foreground">
						{walletOwner.id === organization.id
							? m.No_authoring_build()
							: m.No_authoring_build_public_wallet()}
					</T>
				{:else}
					{@const platforms = modePlatforms(buildPlatforms(opts.builds), mode)}
					{@const records = toDeviceRecords(opts.devices, platforms)}
					{@const selectedRecord = records.find((r) => r.path === selectedDevice?.path)}
					<div class="space-y-5">
						<div class="space-y-2">
							<Label id="{wallet.id}-choice-label">{m.Authoring_question()}</Label>
							<RadioGroup.Root
								bind:value={() => choice, (v) => setChoice(v as Choice, opts)}
								aria-labelledby="{wallet.id}-choice-label"
								class="grid gap-2 sm:grid-cols-3"
							>
								{@render choiceCard(
									'chat',
									m.Authoring_mode_chat(),
									m.Authoring_mode_chat_description()
								)}
								{@render choiceCard(
									'fcaf',
									m.Authoring_mode_fcaf_write(),
									m.Authoring_mode_fcaf_write_description()
								)}
								{#if failedCount > 0}
									{@render choiceCard(
										'fix',
										m.Authoring_mode_fcaf_fix(),
										m.Authoring_mode_fcaf_fix_description({
											count: failedCount
										})
									)}
								{/if}
							</RadioGroup.Root>
						</div>

						{#if mode === 'fcaf' && platforms.size === 0}
							<T class="text-sm text-muted-foreground"
								>{m.No_fcaf_authoring_build()}</T
							>
						{:else if records.length === 0}
							<T class="text-sm text-muted-foreground">{m.No_authoring_device()}</T>
						{:else}
							{#if choice === 'fix'}
								{@render fixPicker()}
							{/if}

							<div class="space-y-2">
								<Label id="{wallet.id}-device-label">{m.Device()}</Label>
								<Select.Root
									type="single"
									bind:value={
										() => selectedDevice?.path ?? '',
										(v) => selectDevice(v, opts)
									}
								>
									<Select.Trigger
										class="w-full"
										aria-labelledby="{wallet.id}-device-label"
									>
										{#if selectedRecord}
											<span class="truncate"
												>{deviceLabel(selectedRecord)}</span
											>
										{:else}
											<span class="text-muted-foreground"
												>{m.Select_a_device()}</span
											>
										{/if}
									</Select.Trigger>
									<Select.Content>
										{#each records as record (record.path)}
											{@const detail = deviceDetail(record)}
											<Select.Item
												value={record.path}
												label={deviceLabel(record)}
												disabled={!deviceUsable(record)}
											>
												<div class="min-w-0">
													<p class="truncate">{deviceLabel(record)}</p>
													{#if detail}
														<p
															class="truncate text-xs text-muted-foreground"
														>
															{detail}
														</p>
													{/if}
												</div>
											</Select.Item>
										{/each}
									</Select.Content>
								</Select.Root>
							</div>

							{#if selectedDevice}
								<label class="block space-y-2 text-sm">
									<span class="font-medium">{m.Version()}</span>
									<select
										bind:value={selectedBuild}
										class="h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
									>
										{#each buildsForPlatform(opts.builds, selectedDevice.platform) as build (build.identifier)}
											<option value={build.identifier}
												>{buildLabel(build)}</option
											>
										{/each}
									</select>
								</label>
							{/if}

							{#if mode === 'fcaf'}
								<Collapsible.Root bind:open={guidanceOpen} class="space-y-2">
									<Collapsible.Trigger
										class="flex items-center gap-1 text-sm font-medium"
									>
										<ChevronRightIcon
											class={[
												'size-4 transition-transform',
												guidanceOpen && 'rotate-90'
											]}
										/>
										{m.Fcaf_guidance()}
									</Collapsible.Trigger>
									<Collapsible.Content>
										<Textarea
											bind:value={guidance}
											aria-label={m.Fcaf_guidance()}
											maxlength={2000}
											rows={3}
											placeholder={m.Fcaf_guidance_placeholder()}
										/>
									</Collapsible.Content>
								</Collapsible.Root>
							{/if}

							{#if startError}
								<p class="text-sm text-destructive" role="alert">{startError}</p>
							{/if}

							<div class="flex justify-end">
								<Button
									onclick={start}
									disabled={!selectedDevice ||
										!selectedBuild ||
										starting ||
										(choice === 'fix' && fixRoles.length === 0)}
								>
									{#if starting}
										<Spinner size={14} />
									{/if}
									{m.Start_session()}
								</Button>
							</div>
						{/if}
					</div>
				{/if}
			{/if}
		{:catch error}
			<p class="text-sm text-destructive" role="alert">{error.message}</p>
		{/await}
	{/snippet}
</Dialog>

{#snippet choiceCard(value: Choice, title: string, description: string)}
	{@const selected = choice === value}
	<Label
		class={[
			'flex flex-col items-start! justify-start! gap-1 rounded-md border p-3 text-left! font-normal',
			selected ? 'border-primary bg-secondary' : 'cursor-pointer hover:bg-secondary/35'
		]}
	>
		<span class="flex items-start gap-2">
			<RadioGroup.Item {value} class="mt-0.5 shrink-0" />
			<span class="leading-snug font-semibold">{title}</span>
		</span>
		<span class="text-xs text-muted-foreground">{description}</span>
	</Label>
{/snippet}

{#snippet fixPicker()}
	<div class="space-y-2">
		<Label id="{wallet.id}-fix-label">{m.Fcaf_fix_actions()}</Label>
		<Popover.Root bind:open={fixPickerOpen}>
			<Popover.Trigger
				role="combobox"
				aria-expanded={fixPickerOpen}
				aria-labelledby="{wallet.id}-fix-label"
				class={cn(
					buttonVariants({ variant: 'outline' }),
					'w-full justify-between font-normal'
				)}
			>
				<span class={['truncate', fixRoles.length === 0 && 'text-muted-foreground']}>
					{fixRoles.length === 0
						? m.Fcaf_fix_select_actions()
						: m.Fcaf_fix_selected({
								count: fixRoles.length,
								names: fixRoles.join(', ')
							})}
				</span>
				<ChevronsUpDownIcon class="ml-auto size-4 shrink-0 opacity-50" />
			</Popover.Trigger>
			<Popover.Content class="w-(--bits-popover-anchor-width) p-0" align="start">
				<Command.Root>
					<Command.Input placeholder={m.Search()} />
					<Command.List>
						<Command.Empty>{m.No_results_found()}</Command.Empty>
						<Command.Group>
							{#each failedRoles as role (role.role)}
								{@const checked = fixRoles.includes(role.role)}
								{@const failedAt = fixRoleFailedAt(role)}
								<Command.Item
									value={role.role}
									onSelect={() => toggleFixRole(role.role)}
									aria-checked={checked}
									class="items-start"
								>
									<Checkbox
										{checked}
										tabindex={-1}
										aria-hidden="true"
										class="pointer-events-none mt-0.5"
									/>
									<span class="min-w-0 space-y-0.5">
										<span class="block font-mono text-xs break-all"
											>{role.role}</span
										>
										{#if failedAt}
											<span class="block text-xs text-muted-foreground"
												>{failedAt}</span
											>
										{/if}
									</span>
								</Command.Item>
							{/each}
						</Command.Group>
					</Command.List>
				</Command.Root>
			</Popover.Content>
		</Popover.Root>
	</div>
{/snippet}
