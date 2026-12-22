// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { DeviceRecord } from '$lib/pipeline/device/types';

import { describe, expect, it } from 'vitest';

import type {
	FcafCoverageStatus,
	FcafPipelineRun,
	FcafRoleCoverage,
	FcafRoleProgress,
	FcafRoleRun,
	FcafRoleStatus,
	FcafRunStep,
	FcafRunSummary,
	FcafState
} from './api';

import {
	fcafDeviceRecords,
	fixRoleReason,
	modePlatforms,
	pipelineRunLink,
	progressDone,
	queueStatusLabel,
	roleStatusBadge,
	roleStatusLabel,
	runStepFacts,
	runSummaryCounts,
	stateBadge,
	stateHeadline,
	stateLabel,
	stateReason
} from './fcaf';

function progress(role: string, status: FcafRoleStatus): FcafRoleProgress {
	return { role, status, key: '', note: '' };
}

/** A role's run in the last pipeline. */
function run(fields: Partial<FcafRoleRun> = {}): FcafRoleRun {
	return {
		status: 'ok',
		steps_ok: 0,
		steps_failing: 0,
		steps_not_run: 0,
		steps: [],
		run_url: 'https://example.org/my/tests/runs/w/r',
		run_date: '2026-11-30T09:15:00Z',
		...fields
	};
}

/** A coverage entry in a state, as the backend sends it. */
function inState(
	role: string,
	state: FcafState,
	status: FcafCoverageStatus = 'current',
	roleRun: FcafRoleRun | null = null
): FcafRoleCoverage {
	return {
		role,
		summary: '',
		status,
		action: '',
		note: '',
		problems: [],
		fixable: false,
		state,
		run: roleRun
	};
}

/** A device of GET /api/mobile-devices. */
function device(
	path: string,
	platform: string | undefined,
	opts: Partial<Pick<DeviceRecord, 'isOnline' | 'runsAhead'>> = {}
): DeviceRecord {
	return {
		path,
		name: path,
		isOwned: false,
		isPublished: true,
		isOnline: true,
		platform,
		...opts
	};
}

describe('role states', () => {
	it('labels, colours and explains each state', () => {
		const cases: [FcafRoleCoverage, string, string, string][] = [
			[
				inState(
					'a',
					'failed',
					'current',
					run({ status: 'failing', steps_ok: 5, steps_failing: 3, steps_not_run: 1 })
				),
				'Failed',
				'destructive',
				'Failed steps in the last pipeline: 3 of 9.'
			],
			[inState('a', 'to_write', 'missing'), 'To write', 'secondary', 'No action yet.'],
			[
				inState('a', 'to_write', 'unmanaged'),
				'To write',
				'secondary',
				'An action with this name exists, but it was not written as this FCAF action.'
			],
			[
				inState('a', 'out_of_date', 'stale', run()),
				'Out of date',
				'outline',
				'What this action checks changed since it was written.'
			],
			[
				inState('a', 'not_run'),
				'Not run yet',
				'secondary',
				'Written; no pipeline has run it since it was saved.'
			],
			[
				inState('a', 'not_run', 'edited'),
				'Not run yet',
				'secondary',
				'Edited by hand; no pipeline has run it since.'
			],
			[
				inState('a', 'completed', 'current', run({ steps_ok: 4 })),
				'Completed',
				'outline',
				'Completed in the pipeline of 30/11/2026.'
			]
		];
		for (const [role, label, variant, reason] of cases) {
			expect(stateLabel(role.state)).toBe(label);
			expect(stateBadge(role.state).variant).toBe(variant);
			expect(stateReason(role)).toBe(reason);
		}
		expect(stateBadge('completed').class).toContain('green');
		expect(stateBadge('out_of_date').class).toContain('yellow');
		expect(stateBadge('not_run').class).toContain('muted');
	});

	it('heads the sheet with the states that have roles, failed first', () => {
		const counts: Record<FcafState, number> = {
			to_write: 3,
			out_of_date: 1,
			not_run: 0,
			completed: 7,
			failed: 2
		};
		expect(stateHeadline(counts)).toBe('2 failed · 3 to write · 1 out of date · 7 completed');
		expect(
			stateHeadline({ to_write: 0, out_of_date: 0, not_run: 2, completed: 0, failed: 0 })
		).toBe('2 not run yet');
	});
});

describe('runStepFacts', () => {
	it('names the command a step failed at and what the wallet did', () => {
		expect(
			runStepFacts({
				test_ids: [],
				fixture_id: 'f',
				scenario: 'Alpha',
				status: 'failing',
				failed_command: 'Tap on "Share"',
				wallet: 'silent'
			})
		).toEqual({ action: 'Tap on "Share"', wallet: 'fetched the request, never answered' });
	});

	it('says when a failed step has no Maestro command, and leaves out an absent wallet fact', () => {
		expect(
			runStepFacts({ test_ids: [], fixture_id: 'f', scenario: 'Alpha', status: 'failing' })
		).toEqual({
			action: 'no command',
			wallet: ''
		});
	});

	it('says a step did not run when an older report gives no reason', () => {
		expect(
			runStepFacts({ test_ids: [], fixture_id: 'f', scenario: 'Alpha', status: 'not_run' })
		).toEqual({ action: 'Not run', wallet: '' });
	});

	it('gives the reason a step did not run', () => {
		expect(
			runStepFacts({
				test_ids: [],
				fixture_id: 'f',
				scenario: 'Alpha',
				status: 'not_run',
				not_run_reason: 'earlier_action_failed'
			})
		).toEqual({ action: 'an earlier action of the flow failed', wallet: '' });
		expect(
			runStepFacts({
				test_ids: [],
				fixture_id: 'f',
				scenario: 'Alpha',
				status: 'not_run',
				not_run_reason: 'device_disconnected',
				wallet: 'not_received'
			})
		).toEqual({ action: 'the device disconnected', wallet: 'never received the request' });
	});
});

describe('fixRoleReason', () => {
	function failed(...steps: FcafRunStep[]): FcafRoleCoverage {
		return inState('fcaf-present', 'failed', 'current', run({ status: 'failing', steps }));
	}
	const notReached: FcafRunStep = {
		test_ids: [],
		fixture_id: 'a',
		scenario: 'A',
		status: 'not_run',
		not_run_reason: 'not_reached'
	};

	it('gives the command of its first failing step', () => {
		expect(
			fixRoleReason(
				failed(notReached, {
					test_ids: [],
					fixture_id: 'b',
					scenario: 'B',
					status: 'failing',
					failed_command: 'Assert that "Requested data" is visible',
					wallet: 'completed'
				})
			)
		).toBe('failed at Assert that "Requested data" is visible');
	});

	it('says when the failing step has no command', () => {
		expect(
			fixRoleReason(
				failed({ test_ids: [], fixture_id: 'b', scenario: 'B', status: 'failing' })
			)
		).toBe('failed at no command');
	});

	it('gives nothing when the listed steps show no failing one', () => {
		expect(fixRoleReason(failed(notReached))).toBe('');
	});

	it('gives the first code problem of an action edited by hand', () => {
		const edited = {
			...inState('fcaf-present', 'not_run', 'edited'),
			problems: ['the FCAF role fcaf-present must store the screenshot shared', 'another']
		};
		expect(fixRoleReason(edited)).toBe(
			'the FCAF role fcaf-present must store the screenshot shared'
		);
	});
});

describe('runSummaryCounts', () => {
	const summary: FcafRunSummary = {
		pass: 10,
		fail: 2,
		blocked: 0,
		skipped: 0,
		inconclusive: 0,
		not_applicable: 0,
		error: 0,
		total: 12,
		pipeline: 'org/fcaf-relying-party-validation-w',
		created: '2026-11-25 10:00:00.000Z',
		status: '',
		subset: false
	};

	it('counts passed and failed tests, and blocked ones only when some are', () => {
		expect(runSummaryCounts(summary)).toBe('10 passed, 2 failed');
		expect(runSummaryCounts({ ...summary, blocked: 3 })).toBe('10 passed, 2 failed, 3 blocked');
	});

	it('shows how a run without a report ended instead of counts', () => {
		expect(
			runSummaryCounts({ ...summary, pass: 0, fail: 0, total: 0, status: 'timed_out' })
		).toBe('Timed out before validating any test');
	});
});

describe('pipelineRunLink', () => {
	const run: FcafPipelineRun = {
		pipeline: 'org/p',
		pipeline_url: 'https://example.org/my/pipelines/org/p',
		ticket_id: 't',
		device_id: 'org/runner/device',
		status: 'queued',
		skipped: [],
		test_count: 3
	};

	it('links the pipeline while the run has not started', () => {
		expect(pipelineRunLink(run)).toBe(run.pipeline_url);
	});

	it('links the run once it started', () => {
		const url = 'https://example.org/my/tests/runs/wf/run';
		expect(pipelineRunLink({ ...run, run_url: url })).toBe(url);
	});
});

describe('queueStatusLabel', () => {
	it('labels the queue statuses and keeps an unknown one', () => {
		expect(queueStatusLabel('queued')).toBe('In queue');
		expect(queueStatusLabel('running')).toBe('Running');
		expect(queueStatusLabel('not_found')).toBe('Not found');
		expect(queueStatusLabel('paused')).toBe('paused');
	});
});

describe('fcafDeviceRecords', () => {
	it('keeps the Android devices with their own online status', () => {
		const records = fcafDeviceRecords([
			device('a', 'android'),
			device('i', 'ios'),
			device('none', undefined),
			device('b', 'android', { isOnline: false })
		]);
		expect(records.map((r) => r.path)).toEqual(['a', 'b']);
		expect(records.every((r) => r.statusKnown)).toBe(true);
		expect(records[1].isOnline).toBe(false);
	});
});

describe('modePlatforms', () => {
	it('keeps every platform for a chat session', () => {
		expect(modePlatforms(new Set(['android', 'ios']), 'chat')).toEqual(
			new Set(['android', 'ios'])
		);
	});

	it('keeps android only for an FCAF session', () => {
		expect(modePlatforms(new Set(['android', 'ios']), 'fcaf')).toEqual(new Set(['android']));
	});

	it('has no platform for an FCAF session of a wallet without android builds', () => {
		expect(modePlatforms(new Set(['ios']), 'fcaf').size).toBe(0);
	});
});

describe('progressDone', () => {
	it('counts the roles neither pending nor being written', () => {
		const roles = [
			progress('a', 'saved'),
			progress('b', 'working'),
			progress('c', 'pending'),
			progress('d', 'blocked')
		];
		expect(progressDone(roles)).toBe(2);
	});
});

describe('roleStatusBadge', () => {
	it('marks a saved role as success and a blocked one as destructive', () => {
		expect(roleStatusBadge('saved').class).toContain('green');
		expect(roleStatusBadge('blocked').variant).toBe('destructive');
	});

	it('falls back to outline for an unknown status', () => {
		expect(roleStatusBadge('done').variant).toBe('outline');
	});
});

describe('roleStatusLabel', () => {
	it('labels a saved role and shows an unknown status as is', () => {
		expect(roleStatusLabel('saved')).toBe('Saved');
		expect(roleStatusLabel('done')).toBe('done');
	});
});
