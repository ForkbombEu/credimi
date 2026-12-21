// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { PipelineStep } from '$lib/pipeline/types';

import { describe, expect, it } from 'vitest';

// Import through the steps index: this step's module and the index import each other.
import { getConfigByTypeOrThrow } from '..';

const HEADLESS_WALLET_DEEPLINK_PLACEHOLDER = '<deeplink-placeholder>';
const headlessWalletStepConfig = getConfigByTypeOrThrow('credimi-headless-wallet');

const step = (id: string, use: string) => ({ id, use, with: {} }) as unknown as PipelineStep;

const previousSteps = [
	step('offer-1', 'credential-offer'),
	step('request-1', 'use-case-verification-deeplink'),
	step('offer-2', 'credential-offer'),
	step('request-2', 'use-case-verification-deeplink'),
	step('call', 'http-request')
];

describe('credimi-headless-wallet step config', () => {
	it.each([
		{
			operation: 'receive',
			deeplink: 'openid-credential-offer://?x=1',
			tx_code: '1234',
			proof_type: 'attestation',
			encrypt: true,
			authorization_details: true,
			federation: false,
			omit_images: false,
			credential_configurations: ['a', 'b']
		},
		{
			operation: 'present',
			deeplink: '${{ create-request.outputs.body.deeplink }}',
			notify_verifier: true,
			omit_images: true,
			credentials: { pid: 'cred-1' },
			disclose: { pid: ['given_name', 'family_name'] }
		},
		{
			operation: 'decline',
			deeplink: 'openid4vp://?request_uri=x',
			error: 'invalid_request',
			error_description: 'no'
		},
		{
			operation: 'receive',
			deeplink: 'openid-credential-offer://?x=2',
			encrypt: false,
			authorization_details: false,
			federation: true,
			strict_areas: ['trust']
		},
		{
			operation: 'present',
			deeplink: 'openid4vp://?request_uri=y',
			notify_verifier: false,
			strict_areas: []
		}
	])('round-trips a $operation step', async (data) => {
		const formData = await headlessWalletStepConfig.deserialize(data);
		expect(headlessWalletStepConfig.serialize(formData)).toEqual(data);
	});

	it('serializes an empty deeplink to the placeholder', async () => {
		const formData = await headlessWalletStepConfig.deserialize({
			operation: 'receive',
			deeplink: HEADLESS_WALLET_DEEPLINK_PLACEHOLDER
		});
		expect(formData.deeplink).toBe('');
		expect(headlessWalletStepConfig.serialize(formData)).toEqual({
			operation: 'receive',
			deeplink: HEADLESS_WALLET_DEEPLINK_PLACEHOLDER
		});
	});

	it('keeps a written step reference', async () => {
		const data = { operation: 'receive', deeplink: '${{ offer-1.outputs }}' };
		const formData = await headlessWalletStepConfig.deserialize(data);
		const serialized = headlessWalletStepConfig.serialize(formData);
		headlessWalletStepConfig.linkProcedure!(serialized, previousSteps);
		expect(serialized).toEqual(data);
	});

	it.each([
		[{ operation: 'sign', deeplink: 'x' }, 'Invalid operation: sign'],
		[{ operation: 'receive', deeplink: 'x', proof_type: 'ldp' }, 'Invalid proof_type: ldp'],
		[{ operation: 'decline', deeplink: 'x', error: 'nope' }, 'Invalid error: nope']
	])('refuses a value the form cannot show: %o', async (data, message) => {
		await expect(headlessWalletStepConfig.deserialize(data)).rejects.toThrow(message);
	});

	it('drops fields of other operations', async () => {
		const formData = await headlessWalletStepConfig.deserialize({
			operation: 'receive',
			deeplink: 'x',
			tx_code: '1'
		});
		formData.operation = 'present';
		expect(headlessWalletStepConfig.serialize(formData)).toEqual({
			operation: 'present',
			deeplink: 'x'
		});
	});

	it.each([
		['receive', '${{offer-2.outputs}}'],
		['present', '${{request-2.outputs}}'],
		['decline', '${{request-2.outputs}}']
	])('links %s to the closest source step', (operation, expected) => {
		const serialized = { operation, deeplink: HEADLESS_WALLET_DEEPLINK_PLACEHOLDER };
		headlessWalletStepConfig.linkProcedure!(serialized, previousSteps);
		expect(serialized.deeplink).toBe(expected);
	});

	it.each([
		[
			'moves a link to an earlier source step to the closest one',
			'${{offer-1.outputs}}',
			'${{offer-2.outputs}}'
		],
		['relinks a link to a step that is gone', '${{removed.outputs}}', '${{offer-2.outputs}}'],
		['keeps a link to a step of another kind', '${{call.outputs}}', '${{call.outputs}}']
	])('%s', (_, deeplink, expected) => {
		const serialized = { operation: 'receive', deeplink };
		headlessWalletStepConfig.linkProcedure!(serialized, previousSteps);
		expect(serialized.deeplink).toBe(expected);
	});

	it('falls back to the placeholder when the linked step is gone and no source is left', () => {
		const serialized = { operation: 'receive', deeplink: '${{offer-1.outputs}}' };
		headlessWalletStepConfig.linkProcedure!(serialized, [step('call', 'http-request')]);
		expect(serialized.deeplink).toBe(HEADLESS_WALLET_DEEPLINK_PLACEHOLDER);
	});

	it('keeps the placeholder without a source step', () => {
		const serialized = { operation: 'receive', deeplink: HEADLESS_WALLET_DEEPLINK_PLACEHOLDER };
		headlessWalletStepConfig.linkProcedure!(serialized, [step('call', 'http-request')]);
		expect(serialized.deeplink).toBe(HEADLESS_WALLET_DEEPLINK_PLACEHOLDER);
	});

	it('never replaces a literal deeplink', () => {
		const serialized = { operation: 'receive', deeplink: 'openid-credential-offer://?x=1' };
		headlessWalletStepConfig.linkProcedure!(serialized, previousSteps);
		expect(serialized.deeplink).toBe('openid-credential-offer://?x=1');
	});

	it('shows the operation on the card', async () => {
		const formData = await headlessWalletStepConfig.deserialize({
			operation: 'decline',
			deeplink: HEADLESS_WALLET_DEEPLINK_PLACEHOLDER
		});
		expect(headlessWalletStepConfig.cardData(formData)).toEqual({
			title: 'Credimi Headless Wallet',
			beforeTitle: 'Decline a presentation request',
			copyText: undefined
		});
	});
});
