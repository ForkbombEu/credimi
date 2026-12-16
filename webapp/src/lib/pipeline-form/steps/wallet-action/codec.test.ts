// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const hubItemsGetOne = vi.fn();
const walletsGetOne = vi.fn();

vi.mock('@/pocketbase', () => ({
	pb: {
		collection: (name: string) => ({
			getOne: name === 'hub_items' ? hubItemsGetOne : walletsGetOne
		})
	}
}));

vi.mock('$lib/canonify/index.js', () => ({
	getRecordByCanonifiedPath: vi.fn()
}));

vi.mock('$lib/pipeline/device/query.js', () => ({
	resolveByPath: vi.fn(async () => undefined)
}));

import { getRecordByCanonifiedPath } from '$lib/canonify/index.js';
import { invalidateWalletHubItemByIdCache } from '$lib/hub';
import { EXTERNAL_VERSION } from '$pipeline-form/execution-target/types.js';

import { deserializeWalletAction } from './codec.js';
import { isStoredWalletActionStepData } from './types.js';

function notFound() {
	return new ClientResponseError({
		status: 404,
		response: { message: "The requested resource wasn't found." }
	});
}

const action = { id: 'action-1', wallet: 'wallet-1', code: 'appId: x\n---\n- tapOn: Ok\n' };

const storedYaml = {
	action_id: 'org-a/my-wallet/reset-and-onboard',
	version_id: EXTERNAL_VERSION
};

describe('deserializeWalletAction stored wallet lookup', () => {
	beforeEach(async () => {
		vi.clearAllMocks();
		hubItemsGetOne.mockReset();
		walletsGetOne.mockReset();
		await invalidateWalletHubItemByIdCache();
		vi.mocked(getRecordByCanonifiedPath).mockResolvedValue(action as never);
	});

	it('falls back to the wallets collection for a wallet missing from hub_items', async () => {
		hubItemsGetOne.mockRejectedValue(notFound());
		walletsGetOne.mockResolvedValue({
			collectionId: 'wallets-id',
			collectionName: 'wallets',
			id: 'wallet-1',
			name: 'My Wallet',
			description: '',
			updated: '2026-01-01 00:00:00.000Z',
			logo: '',
			logo_url: 'https://example.org/logo.png',
			owner: 'org-1',
			canonified_name: 'my-wallet',
			published: false,
			expand: { owner: { id: 'org-1', name: 'Org A', canonified_name: 'org-a' } }
		});

		const data = await deserializeWalletAction(storedYaml);

		expect(isStoredWalletActionStepData(data)).toBe(true);
		if (!isStoredWalletActionStepData(data)) return;
		expect(data.action).toBe(action);
		expect(data.wallet).toMatchObject({
			id: 'wallet-1',
			type: 'wallets',
			name: 'My Wallet',
			avatar_file: null,
			avatar_url: 'https://example.org/logo.png',
			organization_id: 'org-1',
			organization_name: 'Org A',
			organization_canonified_name: 'org-a',
			canonified_name: 'my-wallet',
			path: 'wallets/org-a/my-wallet'
		});
		expect(walletsGetOne).toHaveBeenCalledWith(
			'wallet-1',
			expect.objectContaining({ expand: 'owner' })
		);
	});

	it('propagates hub_items errors other than 404 without reading wallets', async () => {
		const error = new ClientResponseError({ status: 500, response: { message: 'boom' } });
		hubItemsGetOne.mockRejectedValue(error);

		await expect(deserializeWalletAction(storedYaml)).rejects.toBe(error);
		expect(walletsGetOne).not.toHaveBeenCalled();
	});

	it('throws when the wallet is neither in hub_items nor readable in wallets', async () => {
		hubItemsGetOne.mockRejectedValue(notFound());
		walletsGetOne.mockRejectedValue(notFound());

		await expect(deserializeWalletAction(storedYaml)).rejects.toThrow(
			"The requested resource wasn't found."
		);
		expect(walletsGetOne).toHaveBeenCalledTimes(1);
	});
});
