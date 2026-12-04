// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { ClientResponseError } from 'pocketbase';
import { err, ok, Result } from 'true-myth/result';

import { pb } from '@/pocketbase';
import { getExceptionMessage } from '@/utils/errors';

//

export type ClaudeLinkStatus = 'linked' | 'unlinked' | 'error';

/** The caller's organization link to a Claude organization (GET /api/claude-billing). */
export type ClaudeBilling = {
	enabled: boolean;
	status: ClaudeLinkStatus;
	linked_by_name: string;
	linked_at: string;
	error: string;
	/** The organization's daily token budget; 0 means no limit. */
	daily_tokens: number;
	used_today: number;
};

/** Billed tokens of one UTC day. */
export type ClaudeUsageDay = {
	/** `YYYY-MM-DD`. */
	day: string;
	tokens: number;
	requests: number;
};

/** Billed tokens of one authoring session. */
export type ClaudeUsageSession = {
	session_id: string;
	actor_name: string;
	model: string;
	first_at: string;
	last_at: string;
	tokens: number;
	requests: number;
};

/** GET /api/claude-billing/usage: every day of the window, newest first, and its 50 newest sessions. */
export type ClaudeUsage = {
	days: ClaudeUsageDay[];
	sessions: ClaudeUsageSession[];
};

export type ApiFailure = {
	status: number;
	/** The backend's error reason, for example `not_enabled`; empty when unknown. */
	reason: string;
	message: string;
};

//

const BASE = '/api/claude-billing';

function toFailure(e: unknown): ApiFailure {
	if (e instanceof ClientResponseError) {
		const response = e.response as
			| { message?: string; error?: { reason?: string } }
			| undefined;
		return {
			status: e.status,
			reason: response?.error?.reason ?? '',
			message: response?.message || e.message
		};
	}
	return { status: 0, reason: '', message: getExceptionMessage(e) };
}

async function call<T>(
	path: string,
	options: { method?: string; body?: unknown } = {}
): Promise<Result<T, ApiFailure>> {
	try {
		const res = await pb.send<T>(`${BASE}${path}`, {
			method: options.method ?? 'GET',
			body: options.body,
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

export function unlinkClaude(): Promise<Result<{ status: 'unlinked' }, ApiFailure>> {
	return call<{ status: 'unlinked' }>('/unlink', { method: 'POST' });
}

export function setClaudeBudget(dailyTokens: number): Promise<Result<ClaudeBilling, ApiFailure>> {
	return call<ClaudeBilling>('/budget', { method: 'PUT', body: { daily_tokens: dailyTokens } });
}

export async function getClaudeUsage(days = 30): Promise<Result<ClaudeUsage, ApiFailure>> {
	const params = new URLSearchParams({ days: String(days) });
	const res = await call<{
		days: ClaudeUsageDay[] | null;
		sessions: ClaudeUsageSession[] | null;
	}>(`/usage?${params.toString()}`);
	return res.map((r) => ({ days: r.days ?? [], sessions: r.sessions ?? [] }));
}
