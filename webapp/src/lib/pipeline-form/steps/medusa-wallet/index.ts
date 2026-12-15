// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { PipelineStepByType, PipelineStepData, PipelineStepType } from '$lib/pipeline/types';
import type { TypedConfig } from '$pipeline-form/steps/types';

import { WalletCards } from '@lucide/svelte';
import { entities } from '$lib/global/entities';
import { formatLinkedId } from '$pipeline-form/steps/utils.js';

import { m } from '@/i18n';

import {
	defaultMedusaWalletFormData,
	MEDUSA_WALLET_DEEPLINK_PLACEHOLDER,
	MEDUSA_WALLET_ERROR_CODES,
	MEDUSA_WALLET_OPERATIONS,
	medusaWalletOperationLabel,
	type MedusaWalletFormData,
	type MedusaWalletOperation,
	MedusaWalletStepForm
} from './medusa-wallet-step-form.svelte.js';

//

type MedusaWalletStepData = PipelineStepData<PipelineStepByType<'medusa-wallet'>>;

/** The link `formatLinkedId` writes. */
const composerLink = /^\$\{\{([\w-]+)\.outputs\}\}$/;

/** The kind of step that supplies an operation's deeplink when the step names none. */
export function medusaWalletDeeplinkSource(operation: string): PipelineStepType {
	return operation === 'receive' ? 'credential-offer' : 'use-case-verification-deeplink';
}

/** Reports whether a new step takes its deeplink from the step of kind `previous` before it. */
export function medusaWalletUsesPreviousStep(
	w: MedusaWalletStepData,
	previous: string | undefined
): boolean {
	return (
		w.deeplink === MEDUSA_WALLET_DEEPLINK_PLACEHOLDER &&
		previous === medusaWalletDeeplinkSource(w.operation)
	);
}

function serializeMedusaWallet(d: MedusaWalletFormData): MedusaWalletStepData {
	const w: MedusaWalletStepData = {
		operation: d.operation,
		deeplink: d.deeplink.trim() || MEDUSA_WALLET_DEEPLINK_PLACEHOLDER
	};
	if (d.operation === 'receive') {
		if (d.tx_code) w.tx_code = d.tx_code;
		if (d.proof_type) w.proof_type = d.proof_type;
		if (d.encrypt) w.encrypt = true;
		if (d.authorization_details) w.authorization_details = true;
		if (!d.federation) w.federation = false;
		if (d.advanced.credential_configurations) {
			w.credential_configurations = d.advanced.credential_configurations;
		}
	} else if (d.operation === 'present') {
		if (d.notify_verifier) w.notify_verifier = true;
		if (d.advanced.credentials) w.credentials = d.advanced.credentials;
		if (d.advanced.disclose) w.disclose = d.advanced.disclose;
	} else {
		if (d.error) w.error = d.error;
		if (d.error_description) w.error_description = d.error_description;
	}
	return w;
}

function deserializeMedusaWallet(w: MedusaWalletStepData): MedusaWalletFormData {
	const d = defaultMedusaWalletFormData();
	if (!MEDUSA_WALLET_OPERATIONS.includes(w.operation as MedusaWalletOperation)) {
		throw new Error(m.Medusa_wallet_invalid_value({ field: 'operation', value: w.operation }));
	}
	d.operation = w.operation as MedusaWalletOperation;
	// Only the placeholder is the composer's own: a written reference stays as written.
	d.deeplink = w.deeplink === MEDUSA_WALLET_DEEPLINK_PLACEHOLDER ? '' : w.deeplink;
	d.tx_code = w.tx_code ?? '';
	if (w.proof_type !== undefined) {
		if (w.proof_type !== 'jwt' && w.proof_type !== 'attestation') {
			throw new Error(
				m.Medusa_wallet_invalid_value({ field: 'proof_type', value: w.proof_type })
			);
		}
		d.proof_type = w.proof_type;
	}
	d.encrypt = w.encrypt === true;
	d.authorization_details = w.authorization_details === true;
	d.federation = w.federation !== false;
	d.notify_verifier = w.notify_verifier === true;
	if (w.error !== undefined) {
		if (!(MEDUSA_WALLET_ERROR_CODES as readonly string[]).includes(w.error)) {
			throw new Error(m.Medusa_wallet_invalid_value({ field: 'error', value: w.error }));
		}
		d.error = w.error;
	}
	d.error_description = w.error_description ?? '';
	if (w.credential_configurations) {
		d.advanced.credential_configurations = w.credential_configurations;
	}
	if (w.credentials) d.advanced.credentials = w.credentials;
	if (w.disclose) d.advanced.disclose = w.disclose;
	return d;
}

export const medusaWalletStepConfig: TypedConfig<'medusa-wallet', MedusaWalletFormData> = {
	use: 'medusa-wallet',

	display: {
		slug: 'medusa-wallet',
		icon: WalletCards,
		labels: {
			singular: m.Medusa_wallet(),
			plural: m.Medusa_wallet()
		},
		classes: entities.wallets.classes
	},

	initForm: (opts) => new MedusaWalletStepForm(opts),

	serialize: serializeMedusaWallet,

	deserialize: async (w) => deserializeMedusaWallet(w),

	cardData: (d) => ({
		title: m.Medusa_wallet(),
		beforeTitle: medusaWalletOperationLabel(d.operation),
		copyText: d.deeplink || undefined
	}),

	makeId: (w) => `medusa-wallet-${w.operation}`,

	linkProcedure: (serialized, previousSteps) => {
		const source = medusaWalletDeeplinkSource(serialized.operation);
		// A link in the form the composer writes follows the closest source step as
		// steps move or go, unless it names an earlier step of another kind.
		const linkedId = composerLink.exec(serialized.deeplink)?.[1];
		const linked = previousSteps.find((s) => 'id' in s && s.id === linkedId);
		const composerOwned =
			serialized.deeplink === MEDUSA_WALLET_DEEPLINK_PLACEHOLDER ||
			(linkedId !== undefined && (linked === undefined || linked.use === source));
		if (!composerOwned) return;
		const step = previousSteps.toReversed().find((s) => s.use === source);
		serialized.deeplink = step ? formatLinkedId(step) : MEDUSA_WALLET_DEEPLINK_PLACEHOLDER;
	}
};
