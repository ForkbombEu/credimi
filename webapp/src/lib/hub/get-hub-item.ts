// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { createCachedFetchLoad } from '$lib/utils/cached-fetch-load.js';
import { ClientResponseError } from 'pocketbase';

import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

import { pb } from '@/pocketbase';

import type { HubItem } from './types.js';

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

/** How long a wallet found only in `wallets` stays cached before hub_items is asked again. */
const WALLET_FALLBACK_TTL = '60 seconds';

/**
 * Id → wallet hub item cache. Reads hub_items (published wallets) and, on a 404,
 * `wallets`, whose rule also lets org members read their own unpublished wallets.
 * A `wallets` entry expires after {@link WALLET_FALLBACK_TTL}, so a wallet published
 * while the page is open gets its hub item. Concurrent `get`s for the same id share
 * one lookup. Failures are not sticky so transient errors (e.g. 429) can be retried.
 */
const walletHubItemByIdCache = createCachedFetchLoad<string, HubItem>({
	timeToLive: (item) => (item.collectionName === 'wallets' ? WALLET_FALLBACK_TTL : Infinity),
	lookup: async (id, fetchFn) => {
		try {
			return await pb.collection('hub_items').getOne<HubItem>(id, {
				fetch: fetchFn,
				requestKey: null
			});
		} catch (cause) {
			if (!(cause instanceof ClientResponseError) || cause.status !== 404) throw cause;
		}
		const wallet = await pb.collection('wallets').getOne<WalletWithOwner>(id, {
			expand: 'owner',
			fetch: fetchFn,
			requestKey: null
		});
		return walletToHubItem(wallet);
	}
});

/**
 * Resolves a wallet id to its hub item, including wallets the caller can read
 * that are not in hub_items (unpublished wallets of their org).
 */
export async function getWalletHubItemById(id: string, options = { fetch }): Promise<HubItem> {
	// getOrError hands back the lookup's own error, so callers can inspect a ClientResponseError.
	const item = await walletHubItemByIdCache.getOrError(id, options);
	if (item instanceof Error) throw item;
	return item;
}

/** Clears cached {@link getWalletHubItemById} lookups. Intended for tests. */
export function invalidateWalletHubItemByIdCache(): Promise<void> {
	return walletHubItemByIdCache.invalidateAll();
}

export async function getHubItemByPath(path: string, options = { fetch }): Promise<HubItem> {
	return hubItemByPathCache.get(path, options);
}

/** Clears cached hub_items path lookups. Intended for tests. */
export function invalidateHubItemByPathCache(): Promise<void> {
	return hubItemByPathCache.invalidateAll();
}
