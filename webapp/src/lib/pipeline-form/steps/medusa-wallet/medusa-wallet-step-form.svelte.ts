// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { BaseForm, type InitFormOptions } from '$pipeline-form/steps/types';

import { m } from '@/i18n';

import Component from './medusa-wallet-step-form.svelte';

//

export type MedusaWalletOperation = 'receive' | 'present' | 'decline';

export type MedusaWalletFormData = {
	operation: MedusaWalletOperation;
	/** Empty: link the closest earlier credential offer or use case verification. */
	deeplink: string;
	tx_code: string;
	proof_type: '' | 'attestation' | 'jwt';
	encrypt: boolean;
	authorization_details: boolean;
	federation: boolean;
	notify_verifier: boolean;
	/** Empty: medusa's default (access_denied). */
	error: string;
	error_description: string;
	/** YAML-only options kept unchanged on edit. */
	advanced: {
		credential_configurations?: string[];
		credentials?: Record<string, string>;
		disclose?: Record<string, string[]>;
	};
};

export const MEDUSA_WALLET_DEEPLINK_PLACEHOLDER = '<deeplink-placeholder>';

export const MEDUSA_WALLET_OPERATIONS: MedusaWalletOperation[] = ['receive', 'present', 'decline'];

export const MEDUSA_WALLET_ERROR_CODES = [
	'access_denied',
	'invalid_request',
	'invalid_request_object',
	'invalid_client',
	'vp_formats_not_supported',
	'invalid_request_uri_method',
	'invalid_transaction_data',
	'invalid_scope',
	'unsupported_response_type'
] as const;

export function medusaWalletOperationLabel(operation: MedusaWalletOperation): string {
	if (operation === 'present') return m.Medusa_wallet_present();
	if (operation === 'decline') return m.Medusa_wallet_decline();
	return m.Medusa_wallet_receive();
}

export function defaultMedusaWalletFormData(): MedusaWalletFormData {
	return {
		operation: 'receive',
		deeplink: '',
		tx_code: '',
		proof_type: '',
		encrypt: false,
		authorization_details: false,
		federation: true,
		notify_verifier: false,
		error: '',
		error_description: '',
		advanced: {}
	};
}

export class MedusaWalletStepForm extends BaseForm<MedusaWalletFormData, MedusaWalletStepForm> {
	readonly Component = Component;

	data = $state<MedusaWalletFormData>(defaultMedusaWalletFormData());
	/** A new step starts by choosing its operation. */
	choosingOperation = $state(false);

	constructor(opts?: InitFormOptions<MedusaWalletFormData>) {
		super(opts);
		if (opts?.initial) {
			this.data = { ...this.data, ...opts.initial };
		}
		this.choosingOperation = !opts?.initial;
	}

	canSave() {
		return !this.choosingOperation;
	}

	getSubmitData() {
		return this.data;
	}

	submit() {
		this.commit();
	}
}
