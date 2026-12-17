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
		status,
		action: `org/wallet/${name}`,
		note: '',
		readiness,
		readiness_detail: {
			failed_command: '',
			broken_steps: 0,
			false_pass_steps: 0,
			finding_steps: 0,
			steps_run: 0,
			scenarios: [],
			run_url: '',
			run_date: '',
			checked_kinds: 0,
			total_kinds: 0,
			agent_checked: false,
			...detail
		}
	};
}

function brokenRole(): FcafRoleCoverage {
	return role('fcaf-engagement-haip-vp', 'broken', {
		failed_command: 'Tap on "Share"',
		broken_steps: 20,
		steps_run: 24,
		scenarios: ['Alpha scenario', 'Beta scenario'],
		run_url: RUN_URL,
		run_date: '2026-11-30T09:15:00Z'
	});
}

function coverage(roles: FcafRoleCoverage[], fields: Partial<FcafCoverage> = {}): FcafCoverage {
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
			status: '',
			subset: false
		},
		run_url: RUN_URL,
		readiness_counts: counts,
		rerun_scenarios: [],
		...fields
	};
}

function renderSheet(
	roles: FcafRoleCoverage[],
	fields: Partial<FcafCoverage> = {},
	isOwner = false
) {
	return render(FcafCoverageRoles, {
		props: {
			coverage: coverage(roles, fields),
			wallet: { id: 'w' } as WalletsResponse,
			walletOwner: { canonified_name: 'org' },
			isOwner
		}
	});
}

/** The roles in the server's order (broken first, then by readiness). */
const ROLES = [
	brokenRole(),
	role('r-missing', 'to_write', {}, 'missing'),
	role('r-stale', 'out_of_date', {}, 'stale'),
	role('r-partly', 'partly_checked', { checked_kinds: 1, total_kinds: 3 }, 'incomplete'),
	{
		...role('r-not-possible', 'not_possible'),
		note: 'No control to deselect a claim. It tried twice.'
	},
	{
		...role('r-not-run', 'not_run'),
		note: 'The wallet showed dcql-meta-empty#exercise_2 as the present request.'
	},
	role('r-ready', 'ready', { run_url: RUN_URL, run_date: '2026-11-30T09:15:00Z' })
];

describe('FcafCoverageRoles', () => {
	it("renders each state with its badge and reason, in the server's order", async () => {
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
		expect(text[4]).toContain('The agent found the wallet cannot do this role.');
		expect(rows[4].querySelector('p.text-sm')?.textContent?.trim()).toBe(
			'The agent found the wallet cannot do this role.'
		);
		expect(text[5]).toContain('Not run yet');
		expect(text[6]).toContain('Works: ran in the pipeline of 30/11/2026.');
		expect(text[6]).toContain('See the run ↗');
		const command = rows[0].querySelector('.font-mono.text-xs:not(.truncate)');
		expect(command?.textContent).toBe('Tap on "Share"');
		expect(rows[0].querySelector('a')?.getAttribute('href')).toBe(RUN_URL);
		expect(rows[6].querySelector('a')?.getAttribute('href')).toBe(RUN_URL);
		expect(rows[5].querySelector('a')).toBeNull();
	});

	it('heads the sheet with the readiness counts and the last run', async () => {
		const screen = await renderSheet(ROLES);
		await expect
			.element(screen.getByTestId('fcaf-readiness-headline'))
			.toHaveTextContent('1 of 7 roles ready · 1 to write · 1 to fix · 2 to check');
		const last = screen.getByTestId('fcaf-last-run');
		await expect.element(last).toHaveTextContent('40 passed, 3 failed, 2 blocked');
		await expect.element(last).toHaveTextContent(/Last full run: 30 Nov 2026, \d\d:\d\d/);
		await expect
			.element(screen.getByRole('link', { name: 'Open the report ↗' }))
			.toHaveAttribute('href', RUN_URL);
	});

	it('heads the sheet with the last re-run when there is no complete run', async () => {
		const base = coverage(ROLES);
		const screen = await renderSheet(ROLES, {
			run_summary: base.run_summary && { ...base.run_summary, subset: true }
		});
		await expect
			.element(screen.getByTestId('fcaf-last-run'))
			.toHaveTextContent(/Last re-run: 30 Nov 2026, \d\d:\d\d/);
	});

	it("offers the server's re-run scenarios by name to owners", async () => {
		const screen = await renderSheet(
			ROLES,
			{
				rerun_scenarios: [
					{ file: 'fcaf-wallet-solution-relying-party-b', name: 'Beta' },
					{ file: 'fcaf-wallet-solution-relying-party-a', name: 'Alpha' }
				]
			},
			true
		);
		expect(screen.container.textContent).toContain('Beta · Alpha');
		await expect
			.element(screen.getByRole('button', { name: 'Re-run these scenarios' }))
			.toBeInTheDocument();
	});

	it('offers no re-run without scenarios', async () => {
		const screen = await renderSheet(ROLES, {}, true);
		expect(screen.container.textContent).not.toContain('Re-run affected scenarios');
		expect(screen.container.textContent).not.toContain('Re-run these scenarios');
	});

	it("keeps the agent's note collapsed, as written, in every row the server gives one", async () => {
		const screen = await renderSheet(ROLES);
		const summaries = screen.container.querySelectorAll('details > summary');
		const notes = [...summaries].filter(
			(s) => s.textContent?.trim() === "Agent's notes (not verified by a pipeline)"
		);
		const details = notes.map((s) => s.parentElement as HTMLDetailsElement);
		expect(
			details.map((d) =>
				d.closest('[data-testid="fcaf-role"]')?.getAttribute('data-readiness')
			)
		).toEqual(['not_possible', 'not_run']);
		expect(details.map((d) => d.open)).toEqual([false, false]);
		expect(details[0].textContent).toContain('No control to deselect a claim. It tried twice.');
		expect(details[1].textContent).toContain('dcql-meta-empty#exercise_2');
	});
});
