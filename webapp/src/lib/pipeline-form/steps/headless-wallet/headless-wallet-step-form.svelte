<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { SelfProp } from '$lib/renderable';

	import { WithLabel } from '$pipeline-form/steps/_partials/index.js';

	import T from '@/components/ui-custom/t.svelte';
	import { Button } from '@/components/ui/button';
	import { Input } from '@/components/ui/input';
	import { Label } from '@/components/ui/label';
	import { Switch } from '@/components/ui/switch';
	import { m } from '@/i18n';

	import {
		HEADLESS_WALLET_ERROR_CODES,
		HEADLESS_WALLET_OPERATIONS,
		headlessWalletOperationLabel,
		type HeadlessWalletStepForm
	} from './headless-wallet-step-form.svelte.js';
	import OptionPicker from './option-picker.svelte';

	//

	let { self: form }: SelfProp<HeadlessWalletStepForm> = $props();

	const operations = HEADLESS_WALLET_OPERATIONS.map((operation) => ({
		value: operation,
		label: headlessWalletOperationLabel(operation)
	}));
	const proofTypes: { value: '' | 'attestation' | 'jwt'; label: string }[] = [
		{ value: '', label: m.Headless_wallet_default() },
		{ value: 'jwt', label: 'jwt' },
		{ value: 'attestation', label: 'attestation' }
	];
	const errorCodes = [
		{ value: '', label: m.Headless_wallet_default() },
		...HEADLESS_WALLET_ERROR_CODES.map((code) => ({ value: code, label: code }))
	];
</script>

<div class="space-y-6 p-4">
	<OptionPicker
		label={m.Headless_wallet_operation()}
		items={operations}
		bind:value={form.data.operation}
		bind:pending={form.choosingOperation}
		required
	/>

	{#if !form.choosingOperation}
		{#if form.data.operation === 'receive'}
			<WithLabel label={m.Headless_wallet_tx_code()} optional>
				<Input id="headless-wallet-tx-code" bind:value={form.data.tx_code} />
			</WithLabel>

			<OptionPicker
				label={m.Headless_wallet_proof_type()}
				items={proofTypes}
				bind:value={form.data.proof_type}
				optional
			/>

			<div class="flex items-center gap-2">
				<Switch id="headless-wallet-encrypt" bind:checked={form.data.encrypt} />
				<Label for="headless-wallet-encrypt">{m.Headless_wallet_encrypt()}</Label>
			</div>
			<div class="flex items-center gap-2">
				<Switch
					id="headless-wallet-authorization-details"
					bind:checked={form.data.authorization_details}
				/>
				<Label for="headless-wallet-authorization-details">
					{m.Headless_wallet_authorization_details()}
				</Label>
			</div>
			<div class="flex items-center gap-2">
				<Switch id="headless-wallet-federation" bind:checked={form.data.federation} />
				<Label for="headless-wallet-federation">{m.Headless_wallet_federation()}</Label>
			</div>
		{:else if form.data.operation === 'present'}
			<div class="flex items-center gap-2">
				<Switch
					id="headless-wallet-notify-verifier"
					bind:checked={form.data.notify_verifier}
				/>
				<Label for="headless-wallet-notify-verifier"
					>{m.Headless_wallet_notify_verifier()}</Label
				>
			</div>
		{:else}
			<OptionPicker
				label={m.Headless_wallet_error()}
				items={errorCodes}
				bind:value={form.data.error}
				optional
			/>

			<WithLabel label={m.Headless_wallet_error_description()} optional>
				<Input
					id="headless-wallet-error-description"
					bind:value={form.data.error_description}
				/>
			</WithLabel>
		{/if}
	{/if}

	{#if form.intent === 'add'}
		<Button class="w-full" disabled={!form.canSave()} onclick={() => form.submit()}>
			<T>{m.Add_step()}</T>
		</Button>
	{/if}
</div>
