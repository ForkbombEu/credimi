// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { BaseForm, type InitFormOptions } from '$pipeline-form/steps/types';

import { m } from '@/i18n';

import Component from './headless-wallet-step-form.svelte';

//

export type HeadlessWalletOperation = 'receive' | 'present' | 'decline';

export type HeadlessWalletFormData = {
	operation: HeadlessWalletOperation;
	/** Empty: link the closest earlier credential offer or use case verification. */
	deeplink: string;
	tx_code: string;
	proof_type: '' | 'attestation' | 'jwt';
	encrypt: boolean;
	authorization_details: boolean;
	federation: boolean;
	notify_verifier: boolean;
	/** Empty: the wallet's default (access_denied). */
	error: string;
	error_description: string;
	/** YAML-only options kept unchanged on edit. */
	advanced: {
		credential_configurations?: string[];
		credentials?: Record<string, string>;
		disclose?: Record<string, string[]>;
		strict_areas?: string[];
		omit_images?: boolean;
		/**
		 * Values a switch cannot write: they turn a pipeline-wide option back to
		 * the wallet's default for this step, and stay while the switch is left as is.
		 */
		overrides?: {
			encrypt?: false;
			authorization_details?: false;
			notify_verifier?: false;
			federation?: true;
		};
	};
};

export const HEADLESS_WALLET_DEEPLINK_PLACEHOLDER = '<deeplink-placeholder>';

export const HEADLESS_WALLET_OPERATIONS: HeadlessWalletOperation[] = [
	'receive',
	'present',
	'decline'
];

export const HEADLESS_WALLET_ERROR_CODES = [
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

export function headlessWalletOperationLabel(operation: HeadlessWalletOperation): string {
	if (operation === 'present') return m.Headless_wallet_present();
	if (operation === 'decline') return m.Headless_wallet_decline();
	return m.Headless_wallet_receive();
}

export function defaultHeadlessWalletFormData(): HeadlessWalletFormData {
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

export class HeadlessWalletStepForm extends BaseForm<
	HeadlessWalletFormData,
	HeadlessWalletStepForm
> {
	readonly Component = Component;

	data = $state<HeadlessWalletFormData>(defaultHeadlessWalletFormData());
	/** A new step starts by choosing its operation. */
	choosingOperation = $state(false);

	constructor(opts?: InitFormOptions<HeadlessWalletFormData>) {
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
