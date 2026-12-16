// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('$lib/canonify/index.js', () => ({
	getRecordByCanonifiedPath: vi.fn()
}));

vi.mock('$lib/hub', () => ({
	getWalletHubItemById: vi.fn(),
	getHubItemLogo: vi.fn(),
	getHubItemUrl: vi.fn(() => '/hub/wallet')
}));

vi.mock('$lib', () => ({
	Wallet: {
		Action: {
			getCategoryLabel: () => 'Category',
			isAgentAuthored: () => false
		}
	}
}));

vi.mock('$lib/pipeline/device/query.js', () => ({
	resolveByPath: vi.fn(async () => undefined)
}));

import { EXTERNAL_VERSION, GLOBAL_DEVICE } from '$pipeline-form/execution-target/types.js';

import { walletActionStepConfig } from './index.js';
import { isInlineWalletActionStepData, type StoredWalletActionStepData } from './types.js';

describe('wallet-action inline action_code', () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});

	const inlineYaml = {
		action_code: 'appId: eu.europa.ec.euidi\n---\n- tapOn: Share\n',
		version_id: EXTERNAL_VERSION,
		parameters: { DEEPLINK: '${{ prior.outputs.body.deeplink }}' }
	};

	it('deserializes action_code without network lookups for the action', async () => {
		const data = await walletActionStepConfig.deserialize(inlineYaml);

		expect(isInlineWalletActionStepData(data)).toBe(true);
		if (!isInlineWalletActionStepData(data)) return;

		expect(data.actionCode).toContain('tapOn: Share');
		expect(data.version).toBe(EXTERNAL_VERSION);
		expect(data.device).toBe(GLOBAL_DEVICE);
		expect(data.parameters).toEqual(inlineYaml.parameters);
	});

	it('round-trips action_code through serialize', async () => {
		const data = await walletActionStepConfig.deserialize(inlineYaml);
		expect(walletActionStepConfig.serialize(data)).toEqual({
			action_code: inlineYaml.action_code,
			version_id: EXTERNAL_VERSION,
			parameters: inlineYaml.parameters
		});
	});

	it('keeps actions through deserialize, the pass-through form and serialize', async () => {
		const actionsYaml = {
			version_id: EXTERNAL_VERSION,
			parameters: { lang: 'en' },
			actions: [
				{
					id: 'tenant/wallet/issue-pid',
					parameters: { deeplink: '${{ issue.outputs.body.deeplink }}' }
				},
				{ code: inlineYaml.action_code, parameters: inlineYaml.parameters }
			]
		};
		const data = await walletActionStepConfig.deserialize(actionsYaml);
		expect(walletActionStepConfig.makeId(actionsYaml)).toBe('wallet-actions');

		const form = walletActionStepConfig.initForm({
			intent: 'edit',
			initial: data,
			getExecutionTarget: () => undefined,
			isExecutionTargetLocked: () => false
		});
		expect(form.canSave()).toBe(true);
		const saved = form.getSubmitData();
		if (!saved) throw new Error('the pass-through form must keep the actions');
		expect(walletActionStepConfig.serialize(saved)).toEqual(actionsYaml);
	});

	it('shows custom-code card metadata without exposing the script', async () => {
		const data = await walletActionStepConfig.deserialize(inlineYaml);
		const card = walletActionStepConfig.cardData(data);

		expect(card.title).toBe('Custom wallet action');
		expect(card.beforeTitle).toBe('Inline Maestro');
		expect(card.meta).toMatchObject({
			Code: 'Custom code'
		});
		expect(JSON.stringify(card)).not.toContain('tapOn');
	});

	it('makeId accepts action_code payloads', () => {
		expect(walletActionStepConfig.makeId(inlineYaml)).toBe('inline-maestro');
	});

	it('pass-through form preserves data on submit', async () => {
		const data = await walletActionStepConfig.deserialize(inlineYaml);
		const form = walletActionStepConfig.initForm({
			intent: 'edit',
			initial: data,
			getExecutionTarget: () => undefined,
			isExecutionTargetLocked: () => false
		});

		expect(form.canSave()).toBe(true);
		expect(form.getSubmitData()).toEqual(data);
		expect(walletActionStepConfig.serialize(form.getSubmitData()!)).toEqual({
			action_code: inlineYaml.action_code,
			version_id: EXTERNAL_VERSION,
			parameters: inlineYaml.parameters
		});
	});
});

describe('wallet-action stored card', () => {
	function stored(collectionName: string): StoredWalletActionStepData {
		return {
			kind: 'stored',
			wallet: { collectionName, name: 'Wallet' } as StoredWalletActionStepData['wallet'],
			action: {
				name: 'Issue PID',
				canonified_name: 'issue-pid'
			} as StoredWalletActionStepData['action'],
			version: EXTERNAL_VERSION,
			device: GLOBAL_DEVICE
		};
	}

	it('links a published wallet action to its hub page', () => {
		expect(walletActionStepConfig.cardData(stored('hub_items')).publicUrl).toBe(
			'/hub/wallet#issue-pid'
		);
	});

	it('gives no hub link for an unpublished wallet read from wallets', () => {
		expect(walletActionStepConfig.cardData(stored('wallets')).publicUrl).toBeUndefined();
	});
});
