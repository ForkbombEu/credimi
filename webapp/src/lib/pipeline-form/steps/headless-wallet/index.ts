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
	defaultHeadlessWalletFormData,
	HEADLESS_WALLET_DEEPLINK_PLACEHOLDER,
	HEADLESS_WALLET_ERROR_CODES,
	HEADLESS_WALLET_OPERATIONS,
	headlessWalletOperationLabel,
	type HeadlessWalletFormData,
	type HeadlessWalletOperation,
	HeadlessWalletStepForm
} from './headless-wallet-step-form.svelte.js';

//

type HeadlessWalletStepData = PipelineStepData<PipelineStepByType<'credimi-headless-wallet'>>;

/** The link `formatLinkedId` writes. */
const composerLink = /^\$\{\{([\w-]+)\.outputs\}\}$/;

/** The kind of step that supplies an operation's deeplink when the step names none. */
function headlessWalletDeeplinkSource(operation: string): PipelineStepType {
	return operation === 'receive' ? 'credential-offer' : 'use-case-verification-deeplink';
}

/** Reports whether a new step takes its deeplink from the step of kind `previous` before it. */
export function headlessWalletUsesPreviousStep(
	w: HeadlessWalletStepData,
	previous: string | undefined
): boolean {
	return (
		w.deeplink === HEADLESS_WALLET_DEEPLINK_PLACEHOLDER &&
		previous === headlessWalletDeeplinkSource(w.operation)
	);
}

function serializeHeadlessWallet(d: HeadlessWalletFormData): HeadlessWalletStepData {
	const w: HeadlessWalletStepData = {
		operation: d.operation,
		deeplink: d.deeplink.trim() || HEADLESS_WALLET_DEEPLINK_PLACEHOLDER
	};
	const overrides = d.advanced.overrides ?? {};
	if (d.advanced.strict_areas) w.strict_areas = d.advanced.strict_areas;
	w.omit_images = d.advanced.omit_images;
	if (d.operation === 'receive') {
		if (d.tx_code) w.tx_code = d.tx_code;
		if (d.proof_type) w.proof_type = d.proof_type;
		w.encrypt = d.encrypt || overrides.encrypt;
		w.authorization_details = d.authorization_details || overrides.authorization_details;
		w.federation = d.federation ? overrides.federation : false;
		if (d.advanced.credential_configurations) {
			w.credential_configurations = d.advanced.credential_configurations;
		}
	} else if (d.operation === 'present') {
		w.notify_verifier = d.notify_verifier || overrides.notify_verifier;
		if (d.advanced.credentials) w.credentials = d.advanced.credentials;
		if (d.advanced.disclose) w.disclose = d.advanced.disclose;
	} else {
		if (d.error) w.error = d.error;
		if (d.error_description) w.error_description = d.error_description;
	}
	return omitUndefined(w);
}

function omitUndefined<T extends object>(value: T): T {
	return Object.fromEntries(Object.entries(value).filter(([, v]) => v !== undefined)) as T;
}

function deserializeHeadlessWallet(w: HeadlessWalletStepData): HeadlessWalletFormData {
	const d = defaultHeadlessWalletFormData();
	if (!HEADLESS_WALLET_OPERATIONS.includes(w.operation as HeadlessWalletOperation)) {
		throw new Error(
			m.Headless_wallet_invalid_value({ field: 'operation', value: w.operation })
		);
	}
	d.operation = w.operation as HeadlessWalletOperation;
	// Only the placeholder is the composer's own: a written reference stays as written.
	d.deeplink = w.deeplink === HEADLESS_WALLET_DEEPLINK_PLACEHOLDER ? '' : w.deeplink;
	d.tx_code = w.tx_code ?? '';
	if (w.proof_type !== undefined) {
		if (w.proof_type !== 'jwt' && w.proof_type !== 'attestation') {
			throw new Error(
				m.Headless_wallet_invalid_value({ field: 'proof_type', value: w.proof_type })
			);
		}
		d.proof_type = w.proof_type;
	}
	d.encrypt = w.encrypt === true;
	d.authorization_details = w.authorization_details === true;
	d.federation = w.federation !== false;
	d.notify_verifier = w.notify_verifier === true;
	if (w.error !== undefined) {
		if (!(HEADLESS_WALLET_ERROR_CODES as readonly string[]).includes(w.error)) {
			throw new Error(m.Headless_wallet_invalid_value({ field: 'error', value: w.error }));
		}
		d.error = w.error;
	}
	d.error_description = w.error_description ?? '';
	if (w.credential_configurations) {
		d.advanced.credential_configurations = w.credential_configurations;
	}
	if (w.credentials) d.advanced.credentials = w.credentials;
	if (w.disclose) d.advanced.disclose = w.disclose;
	if (w.strict_areas) d.advanced.strict_areas = w.strict_areas;
	if (w.omit_images !== undefined) d.advanced.omit_images = w.omit_images;
	const overrides = {
		encrypt: w.encrypt === false ? (false as const) : undefined,
		authorization_details: w.authorization_details === false ? (false as const) : undefined,
		notify_verifier: w.notify_verifier === false ? (false as const) : undefined,
		federation: w.federation === true ? (true as const) : undefined
	};
	if (Object.values(overrides).some((v) => v !== undefined)) d.advanced.overrides = overrides;
	return d;
}

export const headlessWalletStepConfig: TypedConfig<
	'credimi-headless-wallet',
	HeadlessWalletFormData
> = {
	use: 'credimi-headless-wallet',

	display: {
		slug: 'credimi-headless-wallet',
		icon: WalletCards,
		labels: {
			singular: m.Headless_wallet(),
			plural: m.Headless_wallet()
		},
		classes: entities.wallets.classes
	},

	initForm: (opts) => new HeadlessWalletStepForm(opts),

	serialize: serializeHeadlessWallet,

	deserialize: async (w) => deserializeHeadlessWallet(w),

	cardData: (d) => ({
		title: m.Headless_wallet(),
		beforeTitle: headlessWalletOperationLabel(d.operation),
		copyText: d.deeplink || undefined
	}),

	makeId: (w) => `headless-wallet-${w.operation}`,

	linkProcedure: (serialized, previousSteps) => {
		const source = headlessWalletDeeplinkSource(serialized.operation);
		// A link in the form the composer writes follows the closest source step as
		// steps move or go, unless it names an earlier step of another kind.
		const linkedId = composerLink.exec(serialized.deeplink)?.[1];
		const linked = previousSteps.find((s) => 'id' in s && s.id === linkedId);
		const composerOwned =
			serialized.deeplink === HEADLESS_WALLET_DEEPLINK_PLACEHOLDER ||
			(linkedId !== undefined && (linked === undefined || linked.use === source));
		if (!composerOwned) return;
		const step = previousSteps.toReversed().find((s) => s.use === source);
		serialized.deeplink = step ? formatLinkedId(step) : HEADLESS_WALLET_DEEPLINK_PLACEHOLDER;
	}
};
