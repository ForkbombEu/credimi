// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { ok } from 'true-myth/result';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { page, userEvent } from 'vitest/browser';

import type { OrganizationsResponse, WalletsResponse } from '@/pocketbase/types';

import '../../routes/layout.css';
import type { AuthorDevice, BuildOption, FcafCoverage, FcafRoleCoverage, FcafState } from './api';

const api = vi.hoisted(() => ({
	listDevices: vi.fn(),
	listBuilds: vi.fn(),
	getFcafCoverage: vi.fn(),
	startSession: vi.fn()
}));
const goto = vi.hoisted(() => vi.fn());

vi.mock('./api', async (importOriginal) => ({
	...(await importOriginal<typeof import('./api')>()),
	...api
}));
vi.mock('@/i18n', async (importOriginal) => ({
	...(await importOriginal<typeof import('@/i18n')>()),
	goto
}));

import StartSessionButton from './start-session-button.svelte';

function device(name: string, fields: Partial<AuthorDevice> = {}): AuthorDevice {
	return {
		path: `org/runner/${name}`,
		name,
		runner_name: 'Runner',
		runner_owner: 'Org',
		model: 'Pixel 7',
		type: 'android_phone',
		platform: 'android',
		is_online: true,
		agent_available: true,
		runs_ahead: 0,
		...fields
	};
}

const BUILD: BuildOption = {
	identifier: 'org/wallet/v1',
	wallet_name: 'Wallet',
	organization_name: 'Org',
	version_tag: 'v1',
	platforms: ['android'],
	source: 'upload'
};

function failedRole(role: string, command: string): FcafRoleCoverage {
	return {
		role,
		summary: '',
		status: 'current',
		action: `org/wallet/${role}`,
		note: '',
		problems: [],
		fixable: true,
		state: 'failed',
		run: {
			status: 'failing',
			steps_ok: 1,
			steps_failing: 1,
			steps_not_run: 0,
			steps: [
				{
					fixture_id: 'a.yaml#a',
					scenario: 'A',
					test_ids: [],
					status: 'failing',
					failed_command: command
				}
			],
			run_url: '',
			run_date: '2026-11-30T09:15:00Z'
		}
	};
}

function coverage(roles: FcafRoleCoverage[]): FcafCoverage {
	const counts: Record<FcafState, number> = {
		to_write: 0,
		out_of_date: 0,
		not_run: 0,
		completed: 0,
		failed: roles.filter((r) => r.state === 'failed').length
	};
	return {
		role_test_ids: {},
		roles,
		warnings: [],
		run_summary: null,
		run_url: '',
		state_counts: counts,
		rerun_scenarios: [],
		rerun_actions: []
	};
}

const org = { id: 'o', canonified_name: 'org' } as OrganizationsResponse;

async function openDialog() {
	render(StartSessionButton, {
		wallet: { id: 'w', canonified_name: 'wallet' } as WalletsResponse,
		walletOwner: org,
		organization: org
	});
	await page.getByRole('button', { name: 'Write with the agent' }).click();
	await expect.element(page.getByRole('radio', { name: /Chat/ })).toBeVisible();
}

const startButton = () => page.getByRole('button', { name: 'Start session' });

beforeEach(() => {
	api.listDevices.mockResolvedValue(ok([device('pixel')]));
	api.listBuilds.mockResolvedValue(ok([BUILD]));
	api.getFcafCoverage.mockResolvedValue(ok(coverage([])));
	api.startSession.mockResolvedValue(ok({ session_id: 's1', device_id: 'd1' }));
	goto.mockResolvedValue(undefined);
});

afterEach(() => {
	vi.clearAllMocks();
	document.body.innerHTML = '';
});

describe('StartSessionButton', () => {
	it('starts a chat session on the preferred device by default', async () => {
		await openDialog();
		await expect.element(page.getByRole('radio', { name: /Chat/ })).toBeChecked();
		await startButton().click();
		expect(api.startSession).toHaveBeenCalledWith(
			'org/runner/pixel',
			'org/wallet/v1',
			'chat',
			[],
			''
		);
		expect(goto).toHaveBeenCalledWith('/my/action-author/s1?device=d1');
	});

	it('starts an FCAF session with the trimmed notes for the agent', async () => {
		await openDialog();
		await page.getByRole('radio', { name: /Write FCAF actions/ }).click();
		await page.getByRole('button', { name: 'Notes for the agent (optional)' }).click();
		await page
			.getByRole('textbox', { name: 'Notes for the agent (optional)' })
			.fill('  Double tap the PIN pad  ');
		await startButton().click();
		expect(api.startSession).toHaveBeenCalledWith(
			'org/runner/pixel',
			'org/wallet/v1',
			'fcaf',
			[],
			'Double tap the PIN pad'
		);
		expect(goto).toHaveBeenCalledWith('/my/action-author/s1?device=d1&mode=fcaf');
	});

	it('hides the fix choice when no action failed', async () => {
		await openDialog();
		await expect.element(page.getByRole('radio', { name: /Write FCAF actions/ })).toBeVisible();
		await expect
			.element(page.getByRole('radio', { name: /Fix FCAF actions/ }))
			.not.toBeInTheDocument();
	});

	it('starts a fix session on the failed actions the user selected only', async () => {
		api.getFcafCoverage.mockResolvedValue(
			ok(
				coverage([
					failedRole('role-a', 'Tap on "Share"'),
					failedRole('role-b', 'Tap on "OK"')
				])
			)
		);
		await openDialog();
		const fix = page.getByRole('radio', { name: /Fix FCAF actions/ });
		await expect.element(fix).toHaveAccessibleName(/\(2\)/);
		await fix.click();

		const picker = page.getByRole('combobox', { name: 'Actions to fix' });
		await expect.element(picker).toHaveTextContent('Select actions');
		await expect.element(startButton()).toBeDisabled();

		await picker.click();
		await expect.element(page.getByText('failed at Tap on "OK"')).toBeVisible();
		await page.getByRole('option', { name: /role-b/ }).click();
		await expect.element(picker).toHaveTextContent('1 selected: role-b');
		await expect.element(startButton()).toBeEnabled();

		await page.getByRole('option', { name: /role-b/ }).click();
		await expect.element(startButton()).toBeDisabled();
		await page.getByRole('option', { name: /role-b/ }).click();
		await page.getByRole('option', { name: /role-a/ }).click();
		await expect.element(picker).toHaveTextContent('2 selected: role-a, role-b');

		await userEvent.keyboard('{Escape}');
		await expect.element(page.getByRole('option', { name: /role-a/ })).not.toBeInTheDocument();
		await startButton().click();
		expect(api.startSession).toHaveBeenCalledWith(
			'org/runner/pixel',
			'org/wallet/v1',
			'fcaf',
			['role-a', 'role-b'],
			''
		);
	});

	it('preselects the preferred device and lists the unusable ones disabled with their reason', async () => {
		api.listDevices.mockResolvedValue(
			ok([
				device('busy', { runs_ahead: 2 }),
				device('free'),
				device('no-agent', { agent_available: false }),
				device('down', { is_online: false })
			])
		);
		await openDialog();
		const select = page.getByRole('button', { name: 'Device' });
		await expect.element(select).toHaveTextContent('free · Runner · Online');

		await select.click();
		await expect
			.element(page.getByRole('option', { name: /busy/ }))
			.not.toHaveAttribute('data-disabled');
		await expect.element(page.getByText('Runs ahead: 2', { exact: false })).toBeVisible();
		const noAgent = page.getByRole('option', { name: /no-agent/ });
		await expect.element(noAgent).toHaveAttribute('data-disabled');
		await expect.element(noAgent).toHaveTextContent(/agent/i);
		await expect
			.element(page.getByRole('option', { name: /down · Runner · Offline/ }))
			.toHaveAttribute('data-disabled');
	});
});
