// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import type { WalletsResponse } from '@/pocketbase/types';

import '../../routes/layout.css';
import type {
	FcafCoverage,
	FcafCoverageStatus,
	FcafReadiness,
	FcafReadinessDetail,
	FcafRoleCoverage
} from './api';

import FcafCoverageRoles from './fcaf-coverage-roles.svelte';

const RUN_URL = 'https://example.org/my/tests/runs/wf/run';

function role(
	name: string,
	readiness: FcafReadiness,
	detail: Partial<FcafReadinessDetail> = {},
	status: FcafCoverageStatus = 'current'
): FcafRoleCoverage {
	return {
		role: name,
		summary: '',
		fails_when: '',
		outcome: '',
		category: '',
		starts_from: [],
		status,
		action: `org/wallet/${name}`,
		role_sha256: '',
		result: '',
		note: 'Raw note on fcaf-wallet-solution-relying-party-x#present-request.',
		missing_fixtures: [],
		fcaf_replays: [],
		run: null,
		verdict: '',
		verdict_source: '',
		unreviewed: false,
		discard_restores: false,
		discard_blocked: false,
		readiness,
		readiness_detail: {
			failed_command: '',
			broken_steps: 0,
			false_pass_steps: 0,
			finding_steps: 0,
			unjudged_steps: 0,
			steps_run: 0,
			scenarios: [],
			run_url: '',
			run_date: '',
			checked_kinds: 0,
			total_kinds: 0,
			note: '',
			notes: '',
			...detail
		}
	};
}

/** A broken role whose run failed on 20 requests: their fixture IDs stay in its run only. */
function brokenRole(): FcafRoleCoverage {
	const fixtures = Array.from(
		{ length: 20 },
		(_, i) => `fcaf-wallet-solution-relying-party-s${i % 4}#present-${i}`
	);
	const broken = role('fcaf-engagement-haip-vp', 'broken', {
		failed_command: 'Tap on "Share"',
		broken_steps: 20,
		steps_run: 24,
		scenarios: ['Alpha scenario', 'Beta scenario'],
		run_url: RUN_URL,
		run_date: '2026-11-30T09:15:00Z'
	});
	broken.missing_fixtures = fixtures.slice(0, 3);
	broken.run = {
		status: 'failing',
		verdict: 'failing',
		false_pass_steps: 0,
		failed_steps: 20,
		failed_command: 'Tap on "Share"',
		fixture_id: fixtures[0],
		failed_fixtures: fixtures,
		finding_steps: 0,
		finding_fixtures: [],
		unjudged_steps: 0,
		unjudged_fixtures: [],
		steps_run: 24,
		failed_tests: ['WS_RP_X_01'],
		tests_failed: 1,
		tests_run: 2,
		run_url: RUN_URL
	};
	return broken;
}

function coverage(roles: FcafRoleCoverage[]): FcafCoverage {
	const counts: Record<FcafReadiness, number> = {
		broken: 0,
		cannot_judge: 0,
		to_write: 0,
		out_of_date: 0,
		partly_checked: 0,
		not_possible: 0,
		not_run: 0,
		ready: 0
	};
	for (const r of roles) counts[r.readiness]++;
	return {
		suite: 'wallet_solution/relying_party',
		roles,
		warnings: [],
		run_summary: {
			pass: 40,
			fail: 3,
			blocked: 2,
			skipped: 0,
			inconclusive: 0,
			not_applicable: 0,
			error: 0,
			total: 45,
			pipeline: 'org/fcaf',
			created: '2026-11-30 09:15:00.000Z',
			status: ''
		},
		run_url: RUN_URL,
		readiness_counts: counts
	};
}

function renderSheet(roles: FcafRoleCoverage[]) {
	return render(FcafCoverageRoles, {
		props: {
			coverage: coverage(roles),
			wallet: { id: 'w' } as WalletsResponse,
			walletOwner: { canonified_name: 'org' },
			isOwner: false,
			reviewing: '',
			reviewErrors: {},
			onKeep: () => {},
			onDiscard: () => {}
		}
	});
}

const ROLES = [
	role('r-ready', 'ready', { run_url: RUN_URL, run_date: '2026-11-30T09:15:00Z' }),
	role('r-not-run', 'not_run', {
		notes: 'The wallet showed TextualEncoding 004 (present request).'
	}),
	role('r-not-possible', 'not_possible', { note: 'No control to deselect a claim.' }),
	role('r-partly', 'partly_checked', { checked_kinds: 1, total_kinds: 3 }, 'incomplete'),
	role('r-stale', 'out_of_date', {}, 'stale'),
	role('r-missing', 'to_write', {}, 'missing'),
	brokenRole()
];

describe('FcafCoverageRoles', () => {
	it('renders each state with its badge and reason, what needs work first', async () => {
		const screen = await renderSheet(ROLES);
		const rows = screen.container.querySelectorAll('[data-testid="fcaf-role"]');
		expect([...rows].map((r) => r.getAttribute('data-readiness'))).toEqual([
			'broken',
			'to_write',
			'out_of_date',
			'partly_checked',
			'not_possible',
			'not_run',
			'ready'
		]);
		const text = [...rows].map((r) => r.textContent?.replace(/\s+/g, ' ').trim());
		expect(text[0]).toContain('Broken');
		expect(text[0]).toContain('Stopped at Tap on "Share" on 20 of 24 requests');
		expect(text[0]).toContain('in: Alpha scenario · Beta scenario');
		expect(text[0]).toContain('See where it stopped ↗');
		expect(text[1]).toContain('To write');
		expect(text[1]).toContain('No action yet.');
		expect(text[2]).toContain('The role changed since this action was written.');
		expect(text[3]).toContain('Checked by the agent on 1 of 3 kinds of request.');
		expect(text[4]).toContain('No control to deselect a claim.');
		expect(text[5]).toContain('Not run yet');
		expect(text[6]).toContain('Works: ran in the pipeline of 30/11/2026.');
		const command = rows[0].querySelector('.font-mono.text-xs:not(.truncate)');
		expect(command?.textContent).toBe('Tap on "Share"');
		expect(rows[0].querySelector('a')?.getAttribute('href')).toBe(RUN_URL);
	});

	it('shows no fixture ID and no test result in the rows', async () => {
		const screen = await renderSheet(ROLES);
		const list = screen.container.querySelector('ul');
		expect(list?.textContent).not.toContain('#');
		expect(list?.textContent).not.toMatch(/WS_RP|Passed|Wallet finding|tests/);
	});

	it('heads the sheet with the readiness counts and the last run', async () => {
		const screen = await renderSheet(ROLES);
		await expect
			.element(screen.getByTestId('fcaf-readiness-headline'))
			.toHaveTextContent('1 of 7 roles ready · 1 to write · 1 to fix · 2 to check');
		const last = screen.getByTestId('fcaf-last-run');
		await expect.element(last).toHaveTextContent('40 passed, 3 failed, 2 blocked');
		await expect.element(last).toHaveTextContent(/Last pipeline run: 30 Nov 2026, \d\d:\d\d/);
		await expect
			.element(screen.getByRole('link', { name: 'Open the report ↗' }))
			.toHaveAttribute('href', RUN_URL);
	});

	it("keeps the agent's notes collapsed in their row, only where the server gives them", async () => {
		const screen = await renderSheet(ROLES);
		const summaries = screen.container.querySelectorAll('details > summary');
		const notes = [...summaries].filter(
			(s) => s.textContent?.trim() === "Agent's notes (not verified by a pipeline)"
		);
		expect(notes).toHaveLength(1);
		const details = notes[0].parentElement as HTMLDetailsElement;
		expect(details.open).toBe(false);
		expect(details.closest('[data-testid="fcaf-role"]')?.getAttribute('data-readiness')).toBe(
			'not_run'
		);
		expect(details.textContent).toContain('TextualEncoding 004 (present request)');
		expect(screen.container.textContent).not.toContain('Raw note');
	});
});
