// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { toFailure, type ApiFailure } from '$lib/utils/api-failure';
import { err, ok, Result } from 'true-myth/result';

import { pb } from '@/pocketbase';

//

/** The caller's organization link to a Claude organization (GET /api/claude-billing). */
export type ClaudeBilling = {
	linked: boolean;
	/** The name, else the email, of the owner who linked it; empty when not linked. */
	linked_by_name: string;
	/** RFC 3339; empty when not linked. */
	linked_at: string;
};

//

const BASE = '/api/claude-billing';

async function call<T>(
	path: string,
	options: { method?: string } = {}
): Promise<Result<T, ApiFailure>> {
	try {
		const res = await pb.send<T>(`${BASE}${path}`, {
			method: options.method ?? 'GET',
			requestKey: null
		});
		return ok(res);
	} catch (e) {
		return err(toFailure(e));
	}
}

export function getClaudeBilling(): Promise<Result<ClaudeBilling, ApiFailure>> {
	return call<ClaudeBilling>('');
}

/** Starts linking: the caller then opens `redirect` on Claude. */
export function linkClaude(): Promise<Result<{ redirect: string }, ApiFailure>> {
	return call<{ redirect: string }>('/link', { method: 'POST' });
}

export function unlinkClaude(): Promise<Result<ClaudeBilling, ApiFailure>> {
	return call<ClaudeBilling>('/unlink', { method: 'POST' });
}
