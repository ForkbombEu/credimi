// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { ClientResponseError } from 'pocketbase';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const getOne = vi.fn();
const walletsGetOne = vi.fn();
const getFirstListItem = vi.fn();
const filter = vi.fn((expr: string) => expr);

vi.mock('@/pocketbase', () => ({
	pb: {
		filter: (...args: unknown[]) => filter(...args),
		collection: (name: string) => ({
			getOne: (...args: unknown[]) => (name === 'wallets' ? walletsGetOne : getOne)(...args),
			getFirstListItem: (...args: unknown[]) => getFirstListItem(...args)
		})
	}
}));

import {
	getHubItemByPath,
	getWalletHubItemById,
	invalidateHubItemByPathCache,
	invalidateWalletHubItemByIdCache
} from './get-hub-item.js';

describe('getHubItem cache (shared)', () => {
	beforeEach(async () => {
		getOne.mockReset();
		getFirstListItem.mockReset();
		filter.mockClear();
		await invalidateWalletHubItemByIdCache();
		await invalidateHubItemByPathCache();
	});

	it('dedupes concurrent lookups for the same key into one network call', async () => {
		let resolveGet!: (value: { id: string; name: string }) => void;
		getOne.mockImplementation(
			() =>
				new Promise((resolve) => {
					resolveGet = resolve;
				})
		);

		const pending = Promise.all([
			getWalletHubItemById('wallet-1'),
			getWalletHubItemById('wallet-1'),
			getWalletHubItemById('wallet-1')
		]);

		await vi.waitFor(() => expect(getOne).toHaveBeenCalledTimes(1));

		resolveGet({ id: 'wallet-1', name: 'Demo Wallet' });
		const results = await pending;

		expect(results).toEqual([
			{ id: 'wallet-1', name: 'Demo Wallet' },
			{ id: 'wallet-1', name: 'Demo Wallet' },
			{ id: 'wallet-1', name: 'Demo Wallet' }
		]);
		expect(getOne).toHaveBeenCalledTimes(1);
	});

	it('reuses a successful lookup on later calls', async () => {
		getOne.mockResolvedValue({ id: 'wallet-2', name: 'Cached Wallet' });

		await expect(getWalletHubItemById('wallet-2')).resolves.toEqual({
			id: 'wallet-2',
			name: 'Cached Wallet'
		});
		await expect(getWalletHubItemById('wallet-2')).resolves.toEqual({
			id: 'wallet-2',
			name: 'Cached Wallet'
		});

		expect(getOne).toHaveBeenCalledTimes(1);
	});

	it('does not sticky-cache failures so a later call can succeed', async () => {
		getOne.mockRejectedValueOnce(new Error('429'));
		getOne.mockResolvedValueOnce({ id: 'wallet-3', name: 'Recovered Wallet' });

		await expect(getWalletHubItemById('wallet-3')).rejects.toThrow('429');
		await expect(getWalletHubItemById('wallet-3')).resolves.toEqual({
			id: 'wallet-3',
			name: 'Recovered Wallet'
		});

		expect(getOne).toHaveBeenCalledTimes(2);
	});

	it('looks up distinct keys separately', async () => {
		getOne
			.mockResolvedValueOnce({ id: 'a', name: 'A' })
			.mockResolvedValueOnce({ id: 'b', name: 'B' });

		const [left, right] = await Promise.all([
			getWalletHubItemById('a'),
			getWalletHubItemById('b')
		]);

		expect(left).toEqual({ id: 'a', name: 'A' });
		expect(right).toEqual({ id: 'b', name: 'B' });
		expect(getOne).toHaveBeenCalledTimes(2);
	});
});

describe('getWalletHubItemById lookup', () => {
	beforeEach(async () => {
		getOne.mockReset();
		getFirstListItem.mockReset();
		await invalidateWalletHubItemByIdCache();
	});

	it('resolves via collection getOne', async () => {
		getOne.mockResolvedValue({ id: 'wallet-1', name: 'Demo Wallet' });

		await expect(getWalletHubItemById('wallet-1')).resolves.toEqual({
			id: 'wallet-1',
			name: 'Demo Wallet'
		});

		expect(getOne).toHaveBeenCalledWith('wallet-1', {
			fetch: expect.any(Function),
			requestKey: null
		});
		expect(getFirstListItem).not.toHaveBeenCalled();
	});
});

describe('getWalletHubItemById wallets fallback', () => {
	const notFound = () =>
		new ClientResponseError({
			status: 404,
			response: { message: "The requested resource wasn't found." }
		});
	const wallet = {
		collectionId: 'wallets-id',
		collectionName: 'wallets',
		id: 'wallet-1',
		name: 'Unpublished Wallet',
		canonified_name: 'unpublished-wallet',
		owner: 'org-1',
		expand: { owner: { name: 'Org', canonified_name: 'org' } }
	};

	beforeEach(async () => {
		vi.useFakeTimers();
		getOne.mockReset();
		walletsGetOne.mockReset();
		await invalidateWalletHubItemByIdCache();
	});

	afterEach(() => {
		vi.useRealTimers();
	});

	it('asks hub_items again once a wallets entry is older than 60 seconds', async () => {
		getOne.mockRejectedValueOnce(notFound());
		walletsGetOne.mockResolvedValue(wallet);

		await expect(getWalletHubItemById('wallet-1')).resolves.toMatchObject({
			collectionName: 'wallets',
			path: 'wallets/org/unpublished-wallet'
		});
		vi.advanceTimersByTime(59_000);
		await getWalletHubItemById('wallet-1');
		expect(getOne).toHaveBeenCalledTimes(1);

		getOne.mockResolvedValueOnce({ id: 'wallet-1', collectionName: 'hub_items' });
		vi.advanceTimersByTime(2_000);
		await expect(getWalletHubItemById('wallet-1')).resolves.toEqual({
			id: 'wallet-1',
			collectionName: 'hub_items'
		});
		expect(getOne).toHaveBeenCalledTimes(2);
		expect(walletsGetOne).toHaveBeenCalledTimes(1);

		// A hub_items entry stays cached.
		vi.advanceTimersByTime(3_600_000);
		await getWalletHubItemById('wallet-1');
		expect(getOne).toHaveBeenCalledTimes(2);
	});
});

describe('getHubItemByPath lookup', () => {
	beforeEach(async () => {
		getOne.mockReset();
		getFirstListItem.mockReset();
		filter.mockClear();
		await invalidateHubItemByPathCache();
	});

	it('resolves via getFirstListItem with path filter', async () => {
		getFirstListItem.mockResolvedValue({ id: 'cred-1', path: '/org/cred-a' });

		await expect(getHubItemByPath('/org/cred-a')).resolves.toEqual({
			id: 'cred-1',
			path: '/org/cred-a'
		});

		expect(filter).toHaveBeenCalledWith('path ~ {:path}', { path: '/org/cred-a' });
		expect(getFirstListItem).toHaveBeenCalledWith('path ~ {:path}', {
			fetch: expect.any(Function),
			requestKey: null
		});
		expect(getOne).not.toHaveBeenCalled();
	});
});
