// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { createCachedFetchLoad } from '$lib/utils/cached-fetch-load.js';
import { ClientResponseError } from 'pocketbase';

import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

import { pb } from '@/pocketbase';

import type { HubItem } from './types.js';

/**
 * Id → hub_items record cache. Concurrent `get`s for the same id share one
 * lookup. Failures are not sticky so transient errors (e.g. 429) can be retried.
 */
const hubItemByIdCache = createCachedFetchLoad<string, HubItem>({
	lookup: async (id, fetchFn) => {
		try {
			return await pb.collection('hub_items').getOne<HubItem>(id, {
				fetch: fetchFn,
				requestKey: null
			});
		} catch (cause) {
			throw cause instanceof Error ? cause : new Error('Failed to get hub item by id');
		}
	}
});

/**
 * Path → hub_items record cache. Concurrent `get`s for the same path share one
 * lookup. Failures are not sticky so transient errors (e.g. 429) can be retried.
 */
const hubItemByPathCache = createCachedFetchLoad<string, HubItem>({
	lookup: async (path, fetchFn) => {
		try {
			return await pb
				.collection('hub_items')
				.getFirstListItem<HubItem>(pb.filter('path ~ {:path}', { path }), {
					fetch: fetchFn,
					requestKey: null
				});
		} catch (cause) {
			throw cause instanceof Error ? cause : new Error('Failed to get hub item by path');
		}
	}
});

type WalletWithOwner = WalletsResponse<unknown, { owner?: OrganizationsResponse }>;

/** Builds the hub_items `wallets` row (see the hub_items view query) from a wallets record. */
function walletToHubItem(wallet: WalletWithOwner): HubItem {
	const owner = wallet.expand?.owner;
	const organizationCanonifiedName = owner?.canonified_name ?? '';
	return {
		collectionId: wallet.collectionId,
		collectionName: wallet.collectionName,
		id: wallet.id,
		type: 'wallets',
		name: wallet.name,
		description: wallet.description,
		updated: wallet.updated,
		avatar_file: wallet.logo || null,
		avatar_url: wallet.logo_url || null,
		organization_id: wallet.owner,
		children: [],
		children_count: 0,
		children_search: '',
		canonified_name: wallet.canonified_name,
		organization_name: owner?.name ?? '',
		organization_canonified_name: organizationCanonifiedName,
		path: `wallets/${organizationCanonifiedName}/${wallet.canonified_name}`
	};
}

/**
 * Id → wallet-as-hub-item cache for wallets missing from hub_items (which lists
 * only published wallets). Reads `wallets`, whose rule also lets org members
 * read their own unpublished wallets. Failures are not sticky.
 */
const walletHubItemByIdCache = createCachedFetchLoad<string, HubItem>({
	lookup: async (id, fetchFn) => {
		const wallet = await pb.collection('wallets').getOne<WalletWithOwner>(id, {
			expand: 'owner',
			fetch: fetchFn,
			requestKey: null
		});
		return walletToHubItem(wallet);
	}
});

export async function getHubItemById(id: string, options = { fetch }): Promise<HubItem> {
	return hubItemByIdCache.get(id, options);
}

/**
 * Like {@link getHubItemById} for a wallet id, but also resolves wallets the
 * caller can read that are not in hub_items (unpublished wallets of their org).
 */
export async function getWalletHubItemById(id: string, options = { fetch }): Promise<HubItem> {
	const item = await hubItemByIdCache.getOrError(id, options);
	if (!(item instanceof Error)) return item;
	if (!(item instanceof ClientResponseError) || item.status !== 404) throw item;
	return walletHubItemByIdCache.get(id, options);
}

/** Clears cached hub_items lookups. Intended for tests. */
export function invalidateHubItemByIdCache(): Promise<void> {
	return hubItemByIdCache.invalidateAll();
}

/** Clears cached {@link getWalletHubItemById} lookups. Intended for tests. */
export async function invalidateWalletHubItemByIdCache(): Promise<void> {
	await hubItemByIdCache.invalidateAll();
	await walletHubItemByIdCache.invalidateAll();
}

export async function getHubItemByPath(path: string, options = { fetch }): Promise<HubItem> {
	return hubItemByPathCache.get(path, options);
}

/** Clears cached hub_items path lookups. Intended for tests. */
export function invalidateHubItemByPathCache(): Promise<void> {
	return hubItemByPathCache.invalidateAll();
}
