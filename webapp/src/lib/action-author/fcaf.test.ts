// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import type {
	AuthorDevice,
	FcafCoverageStatus,
	FcafPipelineRun,
	FcafPipelineVerdict,
	FcafReadiness,
	FcafReadinessDetail,
	FcafRoleCoverage,
	FcafRoleProgress,
	FcafRoleRun,
	FcafRoleStatus,
	FcafRunSummary
} from './api';

import {
	affectedScenarios,
	brokenScenarios,
	fcafDeviceRecords,
	fcafPreferredDevice,
	fixableRoles,
	modePlatforms,
	pipelineRunLink,
	progressDone,
	queueStatusLabel,
	readinessBadge,
	readinessHeadline,
	readinessLabel,
	readinessReason,
	replayStatusLabel,
	replayStatusVariant,
	roleStatusLabel,
	roleStatusVariant,
	runSummaryCounts,
	shortFixture,
	sortByReadiness
} from './fcaf';

function progress(role: string, status: FcafRoleStatus): FcafRoleProgress {
	return { role, status, key: '', note: '' };
}

/** An empty readiness detail, as the backend sends for a state that needs none. */
function detail(fields: Partial<FcafReadinessDetail> = {}): FcafReadinessDetail {
	return {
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
		...fields
	};
}

/**
 * A coverage entry whose verdict and readiness follow the backend: the run's when it covered a
 * written action (as if it ran after the save), else the agent's.
 */
function coverage(
	role: string,
	status: FcafCoverageStatus,
	result: FcafRoleCoverage['result'] = '',
	run: FcafRoleRun | null = null
): FcafRoleCoverage {
	const written = status === 'current' || status === 'incomplete';
	const verified = written && run !== null && run.verdict !== 'not_run';
	let readiness: FcafReadiness = 'not_run';
	if (!written) readiness = status === 'stale' ? 'out_of_date' : 'to_write';
	else if (!verified && result === 'unsupported') readiness = 'not_possible';
	else if (verified && run.status === 'failing') readiness = 'broken';
	else if (status === 'incomplete') readiness = 'partly_checked';
	else if (verified) readiness = 'ready';
	return {
		role,
		summary: '',
		fails_when: '',
		outcome: '',
		category: '',
		starts_from: [],
		status,
		action: '',
		role_sha256: '',
		result,
		note: '',
		missing_fixtures: [],
		fcaf_replays: [],
		run,
		verdict: verified ? (run.verdict as FcafPipelineVerdict) : written ? result : '',
		verdict_source: verified ? 'pipeline' : written && result ? 'authoring' : '',
		unreviewed: false,
		discard_restores: false,
		discard_blocked: false,
		readiness,
		readiness_detail: detail()
	};
}

function roleRun(
	status: FcafRoleRun['status'],
	verdict: FcafRoleRun['verdict'] = status === 'ok' ? 'passed' : status,
	failedTests: string[] = []
): FcafRoleRun {
	return {
		status,
		verdict,
		failed_steps: 0,
		false_pass_steps: 0,
		failed_command: '',
		fixture_id: '',
		failed_fixtures: [],
		finding_steps: 0,
		finding_fixtures: [],
		unjudged_steps: 0,
		unjudged_fixtures: [],
		steps_run: 0,
		failed_tests: failedTests,
		tests_failed: failedTests.length,
		tests_run: failedTests.length,
		run_url: ''
	};
}

function device(
	path: string,
	platform: string,
	opts: Partial<Pick<AuthorDevice, 'is_online' | 'agent_available' | 'runs_ahead'>> = {}
): AuthorDevice {
	return {
		path,
		name: path,
		runner_name: 'runner',
		runner_owner: 'org',
		model: 'model',
		type: 'android_phone',
		platform,
		is_online: true,
		agent_available: true,
		billing_options: ['runner'],
		...opts
	};
}

describe('row helpers', () => {
	it('shortens fixture IDs of both suites', () => {
		expect(
			shortFixture(
				'fcaf-wallet-solution-relying-party-status-reference-rejection#offer-missing-uri-credential'
			)
		).toBe('status-reference-rejection#offer-missing-uri-credential');
		expect(shortFixture('fcaf-wallet-solution-attestation-provider-par.yaml#jar')).toBe(
			'par#jar'
		);
		expect(shortFixture('other#x')).toBe('other#x');
	});
});

/** A role in a readiness state with its detail. */
function inState(
	role: string,
	readiness: FcafReadiness,
	fields: Partial<FcafReadinessDetail> = {},
	status: FcafCoverageStatus = 'current'
): FcafRoleCoverage {
	return { ...coverage(role, status), readiness, readiness_detail: detail(fields) };
}

describe('readiness', () => {
	it('labels, colours and explains each state', () => {
		const url = 'https://example.org/my/tests/runs/w/r';
		const cases: [FcafRoleCoverage, string, string, string][] = [
			[
				inState('a', 'broken', {
					failed_command: 'Tap on "Share"',
					broken_steps: 3,
					steps_run: 9,
					run_url: url
				}),
				'Broken',
				'destructive',
				'Stopped at Tap on "Share" on 3 of 9 requests'
			],
			[
				inState('a', 'broken', { broken_steps: 1, steps_run: 1 }),
				'Broken',
				'destructive',
				'Stopped on 1 of 1 requests'
			],
			[
				inState('a', 'broken', { broken_steps: 2, false_pass_steps: 2, steps_run: 6 }),
				'Broken',
				'destructive',
				'Reported success on 2 of 6 requests the wallet never received'
			],
			[
				inState('a', 'cannot_judge', {
					unjudged_steps: 2,
					steps_run: 5,
					scenarios: ['Alpha', 'Beta'],
					run_url: url
				}),
				"Can't be judged",
				'outline',
				"The last pipeline couldn't show whether the wallet received the request, in: Alpha · Beta"
			],
			[
				inState('a', 'cannot_judge', { unjudged_steps: 1, steps_run: 1 }),
				"Can't be judged",
				'outline',
				"The last pipeline couldn't show whether the wallet received the request"
			],
			[inState('a', 'to_write', {}, 'missing'), 'To write', 'outline', 'No action yet.'],
			[
				inState('a', 'to_write', {}, 'unmanaged'),
				'To write',
				'outline',
				'An action with this name exists, but it was not written for this role.'
			],
			[
				inState('a', 'out_of_date', {}, 'stale'),
				'Out of date',
				'outline',
				'The role changed since this action was written.'
			],
			[
				inState('a', 'partly_checked', { checked_kinds: 1, total_kinds: 3 }, 'incomplete'),
				'Partly checked',
				'outline',
				'Checked by the agent on 1 of 3 kinds of request.'
			],
			[
				inState('a', 'not_possible', { note: 'No control to deselect a claim.' }),
				'Not possible',
				'secondary',
				'No control to deselect a claim.'
			],
			[
				inState('a', 'not_possible'),
				'Not possible',
				'secondary',
				'The agent found the wallet cannot do this role.'
			],
			[
				{ ...inState('a', 'not_run'), result: 'passed' },
				'Not run yet',
				'secondary',
				'Checked by the agent; not run in a pipeline yet.'
			],
			[
				inState('a', 'not_run'),
				'Not run yet',
				'secondary',
				'Written; not run in a pipeline yet.'
			],
			[
				inState('a', 'ready', { run_url: url, run_date: '2026-11-30T09:15:00Z' }),
				'Ready',
				'outline',
				'Works: ran in the pipeline of 30/11/2026.'
			],
			[
				inState('a', 'ready', {
					finding_steps: 3,
					steps_run: 8,
					run_url: url,
					run_date: '2026-11-30T09:15:00Z'
				}),
				'Ready',
				'outline',
				'Works: ran in the pipeline of 30/11/2026; the wallet failed 3 of 8 requests (see the report).'
			]
		];
		for (const [role, label, variant, reason] of cases) {
			expect(readinessLabel(role.readiness)).toBe(label);
			expect(readinessBadge(role.readiness).variant).toBe(variant);
			expect(readinessReason(role)).toBe(reason);
		}
		expect(readinessBadge('ready').class).toContain('green');
		expect(readinessBadge('cannot_judge').class).toContain('muted');
		expect(readinessBadge('partly_checked').class).toContain('yellow');
	});

	it('says where a broken role stopped, and nothing for other rows', () => {
		const broken = inState('a', 'broken', { scenarios: ['Alpha', 'Beta'] });
		expect(brokenScenarios(broken)).toBe('in: Alpha · Beta');
		expect(brokenScenarios(inState('a', 'broken'))).toBeUndefined();
		expect(
			brokenScenarios(inState('a', 'cannot_judge', { scenarios: ['Alpha'] }))
		).toBeUndefined();
		expect(brokenScenarios(inState('a', 'ready', { scenarios: ['Alpha'] }))).toBeUndefined();
	});

	it('sorts what needs work first, then by name', () => {
		const roles = [
			inState('z', 'ready'),
			inState('b', 'not_run'),
			inState('a', 'not_run'),
			inState('c', 'not_possible'),
			inState('d', 'partly_checked'),
			inState('e', 'out_of_date'),
			inState('f', 'to_write'),
			inState('h', 'cannot_judge'),
			inState('g', 'broken')
		];
		expect(sortByReadiness(roles).map((r) => r.role)).toEqual([
			'g',
			'h',
			'f',
			'e',
			'd',
			'c',
			'a',
			'b',
			'z'
		]);
	});

	it('heads the sheet with the ready roles and what is left, leaving out zero counts', () => {
		const counts: Record<FcafReadiness, number> = {
			broken: 2,
			cannot_judge: 1,
			to_write: 3,
			out_of_date: 1,
			partly_checked: 4,
			not_possible: 1,
			not_run: 2,
			ready: 7
		};
		expect(readinessHeadline(counts, 21)).toBe(
			'7 of 21 roles ready · 3 to write · 2 to fix · 6 to check'
		);
		expect(
			readinessHeadline(
				{
					...counts,
					ready: 0,
					to_write: 0,
					broken: 0,
					cannot_judge: 0,
					out_of_date: 0,
					partly_checked: 0
				},
				3
			)
		).toBe('0 of 3 roles ready');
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
		status: ''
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
	it('keeps the Android devices, whether their agent runs or not', () => {
		const records = fcafDeviceRecords([
			device('a', 'android', { agent_available: false }),
			device('i', 'ios'),
			device('b', 'android', { is_online: false })
		]);
		expect(records.map((r) => r.path)).toEqual(['a', 'b']);
		expect(records[0].unavailableReason).toBeUndefined();
		expect(records[1].isOnline).toBe(false);
	});
});

describe('fcafPreferredDevice', () => {
	it('prefers an online Android device with the fewest runs ahead, agent or not', () => {
		const preferred = fcafPreferredDevice([
			device('i', 'ios', { runs_ahead: 0 }),
			device('off', 'android', { is_online: false, runs_ahead: 0 }),
			device('busy', 'android', { runs_ahead: 2 }),
			device('free', 'android', { agent_available: false, runs_ahead: 0 })
		]);
		expect(preferred?.path).toBe('free');
	});

	it('finds none without an online Android device', () => {
		expect(fcafPreferredDevice([device('i', 'ios')])).toBeUndefined();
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
			progress('a', 'passed'),
			progress('b', 'working'),
			progress('c', 'pending'),
			progress('d', 'blocked')
		];
		expect(progressDone(roles)).toBe(2);
	});
});

describe('roleStatusVariant', () => {
	it('marks a blocked role as destructive and a passed one as default', () => {
		expect(roleStatusVariant('blocked')).toBe('destructive');
		expect(roleStatusVariant('passed')).toBe('default');
	});

	it('marks a wallet finding as destructive', () => {
		expect(roleStatusVariant('finding')).toBe('destructive');
	});

	it('falls back to outline for an unknown status', () => {
		expect(roleStatusVariant('done')).toBe('outline');
	});
});

describe('roleStatusLabel', () => {
	it('shows an unknown status as is', () => {
		expect(roleStatusLabel('done')).toBe('done');
	});

	it('labels a wallet finding', () => {
		expect(roleStatusLabel('finding')).toBe('Wallet finding');
	});
});

describe('replayStatusLabel and replayStatusVariant', () => {
	it('labels and colours every replay status', () => {
		expect(replayStatusLabel('passed')).toBe('Passed');
		expect(replayStatusLabel('finding')).toBe('Wallet finding');
		expect(replayStatusLabel('action_failed')).toBe('Action failed');
		expect(replayStatusVariant('passed')).toBe('default');
		expect(replayStatusVariant('finding')).toBe('destructive');
		expect(replayStatusVariant('action_failed')).toBe('outline');
	});

	it('keeps an unknown status as is', () => {
		expect(replayStatusLabel('blocked')).toBe('blocked');
		expect(replayStatusVariant('blocked')).toBe('outline');
	});
});

/** A role whose action was saved after the last run: the run stays, verdict and readiness are the agent's. */
function savedAfterRun(role: FcafRoleCoverage): FcafRoleCoverage {
	const readiness = role.status === 'incomplete' ? 'partly_checked' : 'not_run';
	return {
		...role,
		verdict: role.result,
		verdict_source: role.result ? 'authoring' : '',
		readiness:
			role.status === 'current' || role.status === 'incomplete' ? readiness : role.readiness
	};
}

describe('fixableRoles', () => {
	it('keeps the written roles the last pipeline run found failing', () => {
		const roles = [
			coverage('a', 'current', 'passed', roleRun('failing')),
			coverage('b', 'incomplete', '', roleRun('failing')),
			coverage('c', 'current', 'passed', roleRun('ok', 'finding')),
			savedAfterRun(coverage('d', 'current', 'passed', roleRun('failing'))),
			coverage('e', 'stale', 'passed', roleRun('failing')),
			coverage('f', 'missing')
		];
		expect(fixableRoles(roles).map((r) => r.role)).toEqual(['a', 'b']);
	});

	it('leaves out a role whose run is a wallet finding', () => {
		const finding = { ...roleRun('finding'), finding_steps: 1, finding_fixtures: ['x#s1'] };
		expect(fixableRoles([coverage('a', 'current', 'finding', finding)])).toEqual([]);
	});
});

describe('affectedScenarios', () => {
	it('lists the unique, sorted scenarios where fixed roles failed', () => {
		const roles = [
			savedAfterRun(
				coverage('a', 'current', 'passed', {
					...roleRun('failing'),
					failed_steps: 3,
					failed_fixtures: ['b-scenario#s1', 'a-scenario#s2', 'b-scenario#s3']
				})
			),
			savedAfterRun(
				coverage('b', 'incomplete', '', {
					...roleRun('failing'),
					failed_steps: 3,
					failed_fixtures: ['a-scenario#s1', '#orphan', 'c-scenario']
				})
			)
		];
		expect(affectedScenarios(roles)).toEqual(['a-scenario', 'b-scenario', 'c-scenario']);
	});

	it('leaves out pipeline-verified, non-failing, unwritten and unrun roles', () => {
		const failing = { ...roleRun('failing'), failed_steps: 1, failed_fixtures: ['x#s1'] };
		const roles = [
			coverage('a', 'current', 'passed', failing),
			savedAfterRun(
				coverage('b', 'current', 'passed', { ...roleRun('ok'), failed_fixtures: ['y#s1'] })
			),
			savedAfterRun(coverage('c', 'stale', 'passed', failing)),
			savedAfterRun(coverage('d', 'current', 'passed'))
		];
		expect(affectedScenarios(roles)).toEqual([]);
	});

	it('leaves out roles saved with a wallet finding', () => {
		const failing = { ...roleRun('failing'), failed_steps: 1, failed_fixtures: ['x#s1'] };
		const roles = [
			savedAfterRun(coverage('a', 'current', 'finding', failing)),
			savedAfterRun(
				coverage('b', 'current', 'passed', { ...failing, failed_fixtures: ['y#s1'] })
			)
		];
		expect(affectedScenarios(roles)).toEqual(['y']);
	});

	it('leaves out roles whose run is a wallet finding', () => {
		const finding = { ...roleRun('finding'), finding_steps: 1, finding_fixtures: ['x#s1'] };
		expect(
			affectedScenarios([savedAfterRun(coverage('a', 'current', 'passed', finding))])
		).toEqual([]);
	});
});
