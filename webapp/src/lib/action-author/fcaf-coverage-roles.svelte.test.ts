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
	FcafRoleCoverage,
	FcafRoleRun,
	FcafState
} from './api';

import FcafCoverageRoles from './fcaf-coverage-roles.svelte';

const RUN_URL = 'https://example.org/my/tests/runs/wf/run';
const ROLE_RUN_URL = 'https://example.org/my/tests/runs/wf/role-run';

function role(
	name: string,
	state: FcafState,
	status: FcafCoverageStatus = 'current',
	run: FcafRoleRun | null = null
): FcafRoleCoverage {
	return {
		role: name,
		summary: '',
		status,
		action: `org/wallet/${name}`,
		note: '',
		problems: [],
		fixable: false,
		state,
		run
	};
}

function roleRun(fields: Partial<FcafRoleRun> = {}): FcafRoleRun {
	return {
		status: 'ok',
		steps_ok: 0,
		steps_failing: 0,
		steps_not_run: 0,
		steps: [],
		run_url: ROLE_RUN_URL,
		run_date: '2026-11-30T09:15:00Z',
		...fields
	};
}

function failedRole(): FcafRoleCoverage {
	return role(
		'fcaf-engagement-haip-vp',
		'failed',
		'current',
		roleRun({
			status: 'failing',
			steps_ok: 20,
			steps_failing: 2,
			steps_not_run: 1,
			steps: [
				{
					fixture_id: 'alpha.yaml#a',
					test_ids: ['WS_RP_IA_MainInteraction__014', 'WS_RP_IA_MainInteraction__015'],
					scenario: 'Alpha scenario',
					status: 'failing',
					failed_command: 'Tap on "Share"',
					wallet: 'silent'
				},
				{
					fixture_id: 'beta.yaml#b',
					test_ids: [],
					scenario: 'Beta scenario',
					status: 'failing',
					failed_command: 'Tap on "Share"'
				},
				{
					fixture_id: 'gamma.yaml#c',
					test_ids: [],
					scenario: 'Gamma scenario',
					status: 'not_run',
					not_run_reason: 'device_disconnected'
				}
			]
		})
	);
}

function coverage(roles: FcafRoleCoverage[], fields: Partial<FcafCoverage> = {}): FcafCoverage {
	const counts: Record<FcafState, number> = {
		failed: 0,
		to_write: 0,
		out_of_date: 0,
		not_run: 0,
		completed: 0
	};
	for (const r of roles) counts[r.state]++;
	return {
		roles,
		role_test_ids: {},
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
		state_counts: counts,
		rerun_scenarios: [],
		rerun_actions: [],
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

/** The roles in the server's order (failed first, then by state). */
const ROLES = [
	failedRole(),
	{
		...role('r-missing', 'to_write', 'missing'),
		note: 'No control to deselect a claim. It tried twice.'
	},
	role('r-stale', 'out_of_date', 'stale', roleRun({ steps_ok: 2 })),
	{
		...role('r-not-run', 'not_run'),
		note: 'The wallet showed dcql-meta-empty#exercise_2 as the present request.'
	},
	role('r-completed', 'completed', 'current', roleRun({ steps_ok: 4 }))
];

describe('FcafCoverageRoles', () => {
	it("renders each state with its badge and reason, in the server's order", async () => {
		const screen = await renderSheet(ROLES);
		const rows = screen.container.querySelectorAll('[data-testid="fcaf-role"]');
		expect([...rows].map((r) => r.getAttribute('data-state'))).toEqual([
			'failed',
			'to_write',
			'out_of_date',
			'not_run',
			'completed'
		]);
		const text = [...rows].map((r) => r.textContent?.replace(/\s+/g, ' ').trim());
		expect(text[0]).toContain('Failed');
		expect(text[0]).toContain('Failed steps in the last pipeline: 2 of 23.');
		expect(text[1]).toContain('To write');
		expect(text[1]).toContain('No action yet.');
		expect(text[2]).toContain('What this action checks changed since it was written.');
		expect(text[3]).toContain('Not run yet');
		expect(text[3]).toContain('Written; no pipeline has run it since it was saved.');
		expect(text[4]).toContain('Completed in the pipeline of 30/11/2026.');
		expect(rows[0].querySelector('a')?.getAttribute('href')).toBe(ROLE_RUN_URL);
		expect(rows[2].querySelector('a')?.getAttribute('href')).toBe(ROLE_RUN_URL);
		expect(rows[4].querySelector('a')?.getAttribute('href')).toBe(ROLE_RUN_URL);
		expect(rows[1].querySelector('a')).toBeNull();
		expect(rows[3].querySelector('a')).toBeNull();
	});

	it('keeps failures from before the last save behind the previous run disclosure', async () => {
		const screen = await renderSheet([{ ...failedRole(), state: 'not_run' }]);
		const summary = screen.getByText('Previous run · Failed');
		const run = screen.getByTestId('fcaf-role-run');
		const steps = screen.getByTestId('fcaf-role-steps');
		await expect.element(run).not.toBeVisible();
		await expect.element(steps).not.toBeVisible();
		await summary.click();
		await expect.element(run).toBeVisible();
		await expect
			.element(screen.getByRole('link', { name: 'See run ↗' }))
			.toHaveAttribute('href', ROLE_RUN_URL);
		await expect.element(steps).toBeVisible();
		await expect.element(steps).toHaveTextContent('Tap on "Share"');
	});

	it('keeps any run of a not-run role behind the previous run disclosure', async () => {
		const notRun = role('r-not-run', 'not_run', 'current', roleRun({ status: 'not_run' }));
		const screen = await renderSheet([notRun]);
		const run = screen.getByTestId('fcaf-role-run');
		await expect.element(run).not.toBeVisible();
		await screen.getByText('Previous run · Not run').click();
		await expect.element(run).toBeVisible();
	});

	it('explains a failed role with a single failing step', async () => {
		const failed = failedRole();
		failed.run = { ...failed.run!, steps_failing: 1, steps: [failed.run!.steps[0]] };
		const screen = await renderSheet([failed]);
		await expect
			.element(screen.getByText('Failed steps in the last pipeline: 1 of 22.'))
			.toBeVisible();
	});

	it('keeps current failures visible', async () => {
		const screen = await renderSheet([failedRole()]);
		await expect.element(screen.getByTestId('fcaf-role-steps')).toBeVisible();
	});

	it("lists a role's failing and not-run steps as facts, with the command in monospace", async () => {
		const screen = await renderSheet(ROLES);
		const row = screen.container.querySelector('[data-testid="fcaf-role"]');
		expect(
			row
				?.querySelector('[data-testid="fcaf-role-run"]')
				?.textContent?.replace(/\s+/g, ' ')
				.trim()
		).toMatch(/^30 Nov 2026, \d\d:\d\d\s*See run ↗$/);
		const steps = [...(row?.querySelectorAll('[data-testid="fcaf-role-steps"] > li') ?? [])];
		// Each step starts with its scenario's name and ends with the tests reading it.
		expect(steps.map((s) => s.firstElementChild?.textContent)).toEqual([
			'Alpha scenario · a',
			'Beta scenario · b',
			'Gamma scenario · c'
		]);
		expect(steps.map((s) => [...s.querySelectorAll('code')].map((e) => e.textContent))).toEqual(
			[['WS_RP_IA_MainInteraction__014', 'WS_RP_IA_MainInteraction__015'], [], []]
		);
		expect(steps[0].lastElementChild?.querySelector('summary')?.textContent).toBe(
			'FCAF tests reading this step (2)'
		);
		expect(
			steps.map((s) => [...s.querySelectorAll('dt,dd')].map((e) => e.textContent))
		).toEqual([
			['Failed at', 'Tap on "Share"', 'Wallet', 'fetched the request, never answered'],
			['Failed at', 'Tap on "Share"'],
			['Not run', 'the device disconnected']
		]);
		const commands = row?.querySelectorAll('[data-testid="fcaf-role-steps"] dd.font-mono');
		expect([...(commands ?? [])].map((c) => c.textContent)).toEqual([
			'Tap on "Share"',
			'Tap on "Share"'
		]);
	});

	it('counts repeated steps but names each request of a scenario', async () => {
		const failed = failedRole();
		const steps = failed.run!.steps;
		const sdJwt = { ...steps[1], fixture_id: 'beta.yaml#present-sd-jwt' };
		steps.splice(
			0,
			steps.length,
			sdJwt,
			{ ...sdJwt },
			{ ...sdJwt, fixture_id: 'beta.yaml#present-mdoc' },
			{ ...sdJwt, test_ids: ['T1'] }
		);
		const screen = await renderSheet([failed]);
		const rows = screen.container.querySelectorAll('[data-testid="fcaf-role-steps"] > li');
		expect(rows).toHaveLength(3);
		expect(rows[0].textContent).toContain('Beta scenario · present-sd-jwt');
		expect(rows[0].textContent).toContain('×2');
		expect(rows[1].textContent).toContain('Beta scenario · present-mdoc');
		expect(rows[1].textContent).not.toContain('×');
		expect(rows[2].textContent).toContain('FCAF tests reading this step (1)');
	});

	it.each([1, 4])('collapses %i related step tests', async (count) => {
		const failed = failedRole();
		const ids = ['WS_RP_IA_MainInteraction__014', 'T2', 'T3', 'T4'].slice(0, count);
		failed.run!.steps[0].test_ids = ids;
		const screen = await renderSheet([failed]);
		const first = screen.getByText(ids[0], { exact: true });
		await expect.element(first).not.toBeVisible();
		await screen.getByText(`FCAF tests reading this step (${count})`).click();
		await expect.element(first).toBeVisible();
		await expect.element(screen.getByText(ids[count - 1], { exact: true })).toBeVisible();
	});

	it('explains related tests before a run and omits lists for prerequisites', async () => {
		const screen = await renderSheet(
			[
				{
					...role('present', 'to_write', 'missing'),
					summary: 'Show the requested claims.'
				},
				{
					...role('reset', 'completed', 'current', roleRun()),
					summary: 'Reset the wallet.'
				}
			],
			{ role_test_ids: { present: ['WS_RP_IA_MainInteraction__014', 'T2'] } }
		);
		const id = screen.getByText('T2', { exact: true });
		await expect.element(id).not.toBeVisible();
		await screen.getByText('What this action checks').first().click();
		await expect.element(id).not.toBeVisible();
		await screen.getByText('Related FCAF tests (2)').click();
		await expect.element(id).toBeVisible();
		expect(
			screen.container.querySelector('[data-state="completed"]')?.textContent
		).not.toContain('Related FCAF tests');
	});

	it('heads the sheet with the state counts and the last run', async () => {
		const screen = await renderSheet(ROLES);
		await expect
			.element(screen.getByTestId('fcaf-state-headline'))
			.toHaveTextContent(
				'1 failed · 1 to write · 1 out of date · 1 not run yet · 1 completed'
			);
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

	it.each([5, 6])('shows %i updated actions without exposing scenario names', async (count) => {
		const actions = Array.from({ length: count }, (_, i) => 'fcaf-action-' + i);
		const screen = await renderSheet(
			ROLES,
			{
				rerun_actions: actions,
				rerun_scenarios: [{ file: 'internal', name: 'Private scenario name' }]
			},
			true
		);
		const rerun = screen.getByRole('button', { name: 'Validate updated actions' });
		await rerun.click();
		expect(screen.container.textContent).not.toContain('Private scenario name');
		const action = screen.getByText('fcaf-action-0', { exact: true });
		if (count > 5) {
			await expect.element(action).not.toBeVisible();
			await screen.getByText('Actions (6)').click();
		}
		await expect.element(action).toBeVisible();
		await expect.element(screen.getByText(actions[count - 1], { exact: true })).toBeVisible();
	});

	it('offers no re-run without scenarios', async () => {
		const screen = await renderSheet(ROLES, {}, true);
		expect(screen.container.textContent).not.toContain('Validate updated actions');
	});

	it("keeps the agent's note collapsed, as written, in every row the server gives one", async () => {
		const screen = await renderSheet(ROLES);
		const summaries = screen.container.querySelectorAll('details > summary');
		const notes = [...summaries].filter(
			(s) => s.textContent?.trim() === "Agent's notes (not verified by a pipeline)"
		);
		const details = notes.map((s) => s.parentElement as HTMLDetailsElement);
		expect(
			details.map((d) => d.closest('[data-testid="fcaf-role"]')?.getAttribute('data-state'))
		).toEqual(['to_write', 'not_run']);
		expect(details.map((d) => d.open)).toEqual([false, false]);
		expect(details[0].textContent).toContain('No control to deselect a claim. It tried twice.');
		expect(details[1].textContent).toContain('dcql-meta-empty#exercise_2');
	});

	it('marks an action edited by hand and lists the problems of its code', async () => {
		const edited = {
			...role('fcaf-engagement-haip-vp', 'not_run', 'edited'),
			problems: ['the FCAF role fcaf-engagement-haip-vp must store the screenshot shared']
		};
		const screen = await renderSheet([edited, role('fcaf-issue-pid', 'not_run')]);
		await expect
			.element(screen.getByTestId('fcaf-role-edited'))
			.toHaveTextContent('Edited by hand');
		await expect
			.element(screen.getByTestId('fcaf-role-problems'))
			.toHaveTextContent('must store the screenshot shared');
		await expect.element(screen.getByText('Problems in the code:')).toBeVisible();
		// A current role shows neither.
		const rows = screen.container.querySelectorAll('[data-testid="fcaf-role"]');
		expect(rows[1].querySelector('[data-testid="fcaf-role-edited"]')).toBeNull();
		expect(rows[1].querySelector('[data-testid="fcaf-role-problems"]')).toBeNull();
	});
});
