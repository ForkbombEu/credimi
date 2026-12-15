<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import type { SelfProp } from '$lib/renderable';

	import { WithLabel } from '$pipeline-form/steps/_partials/index.js';

	import Select from '@/components/ui-custom/select.svelte';
	import T from '@/components/ui-custom/t.svelte';
	import { Button } from '@/components/ui/button';
	import { Input } from '@/components/ui/input';
	import { Label } from '@/components/ui/label';
	import { Switch } from '@/components/ui/switch';
	import { m } from '@/i18n';

	import {
		MEDUSA_WALLET_ERROR_CODES,
		MEDUSA_WALLET_OPERATIONS,
		medusaWalletOperationLabel,
		type MedusaWalletStepForm
	} from './medusa-wallet-step-form.svelte.js';

	//

	let { self: form }: SelfProp<MedusaWalletStepForm> = $props();

	const operations = MEDUSA_WALLET_OPERATIONS.map((operation) => ({
		value: operation,
		label: medusaWalletOperationLabel(operation)
	}));
	const proofTypes = [
		{ value: '', label: m.Medusa_wallet_proof_type_default() },
		{ value: 'jwt', label: 'jwt' },
		{ value: 'attestation', label: 'attestation' }
	];
	const errorCodes = [
		{ value: '', label: m.Medusa_wallet_proof_type_default() },
		...MEDUSA_WALLET_ERROR_CODES.map((code) => ({ value: code, label: code }))
	];
</script>

<div class="space-y-6 p-4">
	<WithLabel label={m.Medusa_wallet_operation()} required>
		<Select items={operations} bind:value={form.data.operation} />
	</WithLabel>

	<WithLabel label={m.Medusa_wallet_deeplink()} optional>
		<Input id="medusa-wallet-deeplink" bind:value={form.data.deeplink} />
		<p class="mt-1 text-sm text-muted-foreground">{m.Medusa_wallet_deeplink_hint()}</p>
	</WithLabel>

	{#if form.data.operation === 'receive'}
		<WithLabel label={m.Medusa_wallet_tx_code()} optional>
			<Input id="medusa-wallet-tx-code" bind:value={form.data.tx_code} />
		</WithLabel>

		<WithLabel label={m.Medusa_wallet_proof_type()} optional>
			<Select items={proofTypes} bind:value={form.data.proof_type} />
		</WithLabel>

		<div class="flex items-center gap-2">
			<Switch id="medusa-wallet-encrypt" bind:checked={form.data.encrypt} />
			<Label for="medusa-wallet-encrypt">{m.Medusa_wallet_encrypt()}</Label>
		</div>
		<div class="flex items-center gap-2">
			<Switch
				id="medusa-wallet-authorization-details"
				bind:checked={form.data.authorization_details}
			/>
			<Label for="medusa-wallet-authorization-details">
				{m.Medusa_wallet_authorization_details()}
			</Label>
		</div>
		<div class="flex items-center gap-2">
			<Switch id="medusa-wallet-federation" bind:checked={form.data.federation} />
			<Label for="medusa-wallet-federation">{m.Medusa_wallet_federation()}</Label>
		</div>
	{:else if form.data.operation === 'present'}
		<div class="flex items-center gap-2">
			<Switch id="medusa-wallet-notify-verifier" bind:checked={form.data.notify_verifier} />
			<Label for="medusa-wallet-notify-verifier">{m.Medusa_wallet_notify_verifier()}</Label>
		</div>
	{:else}
		<WithLabel label={m.Medusa_wallet_error()} optional>
			<Select items={errorCodes} bind:value={form.data.error} />
		</WithLabel>

		<WithLabel label={m.Medusa_wallet_error_description()} optional>
			<Input id="medusa-wallet-error-description" bind:value={form.data.error_description} />
		</WithLabel>
	{/if}

	{#if form.intent === 'add'}
		<Button class="w-full" onclick={() => form.submit()}>
			<T>{m.Add_step()}</T>
		</Button>
	{/if}
</div>
