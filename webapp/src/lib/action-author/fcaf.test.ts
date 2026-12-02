// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import type {
	AuthorDevice,
	FcafCoverageStatus,
	FcafPipelineRun,
	FcafPipelineVerdict,
	FcafRoleCoverage,
	FcafRoleProgress,
	FcafRoleRun,
	FcafRoleStatus,
	FcafRunSummary
} from './api';

import {
	affectedScenarios,
	coverageCounts,
	coverageLabel,
	coverageVariant,
	coverageVerdict,
	fcafDeviceRecords,
	fcafPreferredDevice,
	fixableRoles,
	groupFixtures,
	headlineMono,
	headlineRequests,
	headlineRequestsLabel,
	headlineRequestsScenarios,
	modePlatforms,
	percent,
	pipelineRunLink,
	progressDone,
	queueStatusLabel,
	replayStatusLabel,
	replayStatusVariant,
	roleHeadline,
	roleRunBadge,
	roleStatusLabel,
	roleStatusVariant,
	runSummaryLine,
	shortFixture,
	shortTestId,
	verifiedByPipeline
} from './fcaf';

function progress(role: string, status: FcafRoleStatus): FcafRoleProgress {
	return { role, status, key: '', note: '' };
}

/** A coverage entry whose verdict follows the backend: the run's when it covered a written action, else the agent's. */
function coverage(
	role: string,
	status: FcafCoverageStatus,
	result: FcafRoleCoverage['result'] = '',
	run: FcafRoleRun | null = null
): FcafRoleCoverage {
	const written = status === 'current' || status === 'incomplete';
	const verified = written && run !== null && run.verdict !== 'not_run';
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
		discard_blocked: false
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
		failed_command: '',
		fixture_id: '',
		failed_fixtures: [],
		finding_steps: 0,
		finding_fixtures: [],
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
		...opts
	};
}

describe('roleRunBadge', () => {
	it('shows a role failing in the last run as the pipeline verdict, without a run badge', () => {
		const role = coverage('a', 'current', 'passed', roleRun('failing'));
		expect(roleRunBadge(role)).toBeUndefined();
		expect(coverageVerdict(role)).toBe('failing');
		expect(coverageLabel('failing')).toBe('Failing in the last run');
		expect(coverageVariant('failing')).toBe('destructive');
	});

	it('keeps the run badge of a role whose verdict does not come from the run', () => {
		expect(roleRunBadge(coverage('a', 'stale', 'passed', roleRun('failing')))).toEqual({
			label: 'Failing in the last run',
			variant: 'destructive'
		});
		expect(roleRunBadge(coverage('a', 'stale', '', roleRun('ok')))).toEqual({
			label: 'Ran in the last run',
			variant: 'secondary'
		});
		expect(roleRunBadge(coverage('a', 'current', 'passed', roleRun('not_run')))).toEqual({
			label: 'Not run in the last run',
			variant: 'outline'
		});
	});

	it('shows no badge for a role the last run did not include', () => {
		expect(roleRunBadge(coverage('a', 'current'))).toBeUndefined();
	});
});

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

	it('groups fixtures by scenario in first-seen order', () => {
		expect(
			groupFixtures([
				'fcaf-wallet-solution-relying-party-b#1',
				'fcaf-wallet-solution-relying-party-a#1',
				'fcaf-wallet-solution-relying-party-b#2'
			])
		).toEqual([
			{ scenario: 'b', count: 2 },
			{ scenario: 'a', count: 1 }
		]);
	});

	it('shortens test IDs', () => {
		expect(shortTestId('WS_RP_STATUS_01')).toBe('STATUS_01');
		expect(shortTestId('WS_AP_PAR_02')).toBe('PAR_02');
		expect(shortTestId('OTHER_WS_RP_1')).toBe('OTHER_WS_RP_1');
	});
});

describe('roleHeadline', () => {
	it('says on how many requests the wallet failed the role check', () => {
		const role = coverage('a', 'current', 'finding', {
			...roleRun('finding'),
			finding_steps: 2,
			finding_fixtures: ['s#1', 's#2'],
			steps_run: 3
		});
		role.fails_when = 'the wallet confirms that the credential was stored';
		expect(roleHeadline(role)).toBe(
			'On 2 of 3 requests the wallet failed the check: the wallet confirms that the credential was stored.'
		);
		expect(headlineMono(role)).toBeUndefined();
		expect(headlineRequests(role)).toEqual(['s#1', 's#2']);
		expect(headlineRequestsLabel(role)).toBe('Show the 2 requests');
	});

	it('counts every request of a wallet finding beyond the listed ones', () => {
		const fixtures = Array.from({ length: 32 }, (_, i) => `s#${i}`);
		const role = coverage('a', 'current', 'finding', {
			...roleRun('finding'),
			finding_steps: 50,
			finding_fixtures: fixtures,
			steps_run: 60
		});
		role.fails_when = 'the wallet accepts it';
		expect(roleHeadline(role)).toBe(
			'On 50 of 60 requests the wallet failed the check: the wallet accepts it.'
		);
		expect(headlineRequests(role)).toEqual(fixtures);
		expect(headlineRequestsLabel(role)).toBe('Show the 50 requests (showing the first 32)');
		expect(headlineRequestsScenarios(role)).toBe('s ×32 (showing the first 32)');
	});

	it('says the list was cut only when the run listed its 32 requests', () => {
		const role = coverage('a', 'current', '', {
			...roleRun('failing'),
			failed_steps: 3,
			failed_fixtures: ['s#1', 't#1']
		});
		expect(headlineRequestsLabel(role)).toBe('Show the 3 requests');
		expect(headlineRequestsScenarios(role)).toBe('s ×1 · t ×1');
	});

	it('names the failed tests of a pipeline finding', () => {
		const role = coverage('a', 'current', '', roleRun('ok', 'finding', ['WS_RP_A', 'WS_RP_B']));
		expect(roleHeadline(role)).toBe('2 FCAF tests failed: A, B.');
		expect(headlineMono(role)).toBe('A, B');
		expect(headlineRequests(role)).toEqual([]);
	});

	it('counts every failed test beyond the listed ones', () => {
		const ids = Array.from({ length: 20 }, (_, i) => `WS_RP_T${i}`);
		const role = coverage('a', 'current', '', {
			...roleRun('ok', 'finding', ids),
			tests_failed: 25,
			tests_run: 30
		});
		expect(roleHeadline(role)).toMatch(/^25 FCAF tests failed: T0, T1, .*, T19\.$/);
	});

	it('says where the action stopped', () => {
		const run = {
			...roleRun('failing'),
			failed_command: 'Tap on "Accept"',
			failed_steps: 40,
			failed_fixtures: Array.from({ length: 32 }, (_, i) => `s#${i}`)
		};
		const role = coverage('a', 'current', '', run);
		expect(roleHeadline(role)).toBe('The action stopped on 40 requests at: Tap on "Accept".');
		expect(headlineMono(role)).toBe('Tap on "Accept"');
		expect(headlineRequests(role)).toHaveLength(32);
		expect(headlineRequestsLabel(role)).toBe('Show the 40 requests (showing the first 32)');
		const short = coverage('a', 'current', '', {
			...run,
			failed_steps: 2,
			failed_fixtures: ['s#1', 's#2']
		});
		expect(roleHeadline(short)).toBe('The action stopped on 2 requests at: Tap on "Accept".');
		expect(headlineRequestsLabel(short)).toBe('Show the 2 requests');
		expect(roleHeadline(coverage('a', 'current', '', roleRun('failing')))).toBe(
			'The action stopped on 1 requests.'
		);
	});

	it('says how many tests passed, or that none checks the role', () => {
		const passed = { ...roleRun('ok'), tests_run: 4 };
		expect(roleHeadline(coverage('a', 'current', '', passed))).toBe('Passed 4 FCAF tests.');
		expect(roleHeadline(coverage('a', 'current', '', roleRun('ok')))).toBe(
			'The action ran; no FCAF test checks this role on its own.'
		);
	});

	it('says a role is blocked or was not run', () => {
		expect(roleHeadline(coverage('a', 'current', '', roleRun('ok', 'blocked')))).toBe(
			'Blocked: evidence the tests need was missing.'
		);
		expect(roleHeadline(coverage('a', 'current', 'passed', roleRun('not_run')))).toBe(
			'Not run in the last pipeline.'
		);
	});

	it('has no headline for an unverified, stale or incomplete role', () => {
		expect(roleHeadline(coverage('a', 'current', 'passed'))).toBeUndefined();
		expect(roleHeadline(coverage('a', 'stale', 'passed'))).toBeUndefined();
		const incomplete = coverage('a', 'incomplete', 'passed');
		incomplete.missing_fixtures = ['s#1'];
		expect(roleHeadline(incomplete)).toBeUndefined();
		expect(headlineRequests(incomplete)).toEqual(['s#1']);
		expect(headlineRequestsLabel(incomplete)).toBe('Show the 1 requests');
	});
});

describe('pipeline verdicts', () => {
	it('shows a finding of the pipeline over a passed agent verdict', () => {
		const role = coverage('a', 'current', 'passed', roleRun('ok', 'finding', ['T1']));
		expect(verifiedByPipeline(role)).toBe(true);
		expect(coverageVerdict(role)).toBe('finding');
	});

	it('shows the pipeline verdict of an incomplete action', () => {
		const role = coverage('a', 'incomplete', '', roleRun('ok', 'blocked'));
		expect(coverageVerdict(role)).toBe('blocked');
		expect(coverageLabel('blocked')).toBe('Blocked');
	});

	it('keeps the agent verdict of a role the run did not cover', () => {
		const role = coverage('a', 'current', 'passed', roleRun('not_run'));
		expect(verifiedByPipeline(role)).toBe(false);
		expect(role.verdict_source).toBe('authoring');
		expect(coverageVerdict(role)).toBe('passed');
	});
});

describe('runSummaryLine', () => {
	it('shows the passed tests over the total', () => {
		const summary: FcafRunSummary = {
			pass: 10,
			fail: 2,
			blocked: 1,
			skipped: 0,
			inconclusive: 0,
			not_applicable: 0,
			error: 0,
			total: 13,
			pipeline: 'org/fcaf-relying-party-validation-w',
			created: '2026-11-25 10:00:00.000Z',
			status: ''
		};
		expect(runSummaryLine(summary)).toBe('10 over 13 tests passed');
	});

	it('shows how a run without a report ended', () => {
		const summary: FcafRunSummary = {
			pass: 0,
			fail: 0,
			blocked: 0,
			skipped: 0,
			inconclusive: 0,
			not_applicable: 0,
			error: 0,
			total: 0,
			pipeline: 'org/fcaf-relying-party-validation-w',
			created: '2026-11-25 10:00:00.000Z',
			status: 'timed_out'
		};
		expect(runSummaryLine(summary)).toBe('Timed out before validating any test');
		expect(runSummaryLine({ ...summary, status: 'failed' })).toBe(
			'Failed before validating any test'
		);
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

describe('coverageVerdict', () => {
	it('shows the verdict of a current action', () => {
		expect(coverageVerdict(coverage('a', 'current', 'unsupported'))).toBe('unsupported');
		expect(coverageVerdict(coverage('a', 'current', 'passed'))).toBe('passed');
		expect(coverageVerdict(coverage('a', 'current', 'finding'))).toBe('finding');
	});

	it('labels a finding coverage as a destructive wallet finding', () => {
		expect(coverageLabel('finding')).toBe('Wallet finding');
		expect(coverageVariant('finding')).toBe('destructive');
	});

	it('marks a current action without a verdict as unrecorded', () => {
		expect(coverageVerdict(coverage('a', 'current'))).toBe('unrecorded');
	});

	it('keeps the status of a stale, missing or unmanaged role', () => {
		expect(coverageVerdict(coverage('a', 'stale', 'passed'))).toBe('stale');
		expect(coverageVerdict(coverage('a', 'missing'))).toBe('missing');
		expect(coverageVerdict(coverage('a', 'unmanaged'))).toBe('unmanaged');
	});

	it('shows an incomplete action as not replayed on every request', () => {
		const role = coverage('a', 'incomplete', 'passed');
		expect(coverageVerdict(role)).toBe('incomplete');
		expect(coverageLabel('incomplete')).toBe('Not replayed on every request');
		expect(coverageVariant('incomplete')).toBe('outline');
	});
});

describe('coverageCounts', () => {
	const none = { passed: 0, finding: 0, failing: 0, blocked: 0 };

	it('counts the written, the recorded and the supported roles', () => {
		const roles = [
			coverage('a', 'current', 'passed'),
			coverage('b', 'current', 'unsupported'),
			coverage('c', 'current'),
			coverage('d', 'missing')
		];
		expect(coverageCounts(roles)).toEqual({
			total: 4,
			written: 3,
			incomplete: 0,
			recorded: 2,
			supported: 1,
			verified: 0,
			verdicts: none,
			unreviewed: 0
		});
	});

	it('counts a wallet finding as recorded, not supported', () => {
		const roles = [coverage('a', 'current', 'passed'), coverage('b', 'current', 'finding')];
		expect(coverageCounts(roles)).toEqual({
			total: 2,
			written: 2,
			incomplete: 0,
			recorded: 2,
			supported: 1,
			verified: 0,
			verdicts: none,
			unreviewed: 0
		});
	});

	it('counts an incomplete action as written, not recorded', () => {
		const roles = [coverage('a', 'current', 'passed'), coverage('b', 'incomplete', 'passed')];
		expect(coverageCounts(roles)).toEqual({
			total: 2,
			written: 2,
			incomplete: 1,
			recorded: 1,
			supported: 1,
			verified: 0,
			verdicts: none,
			unreviewed: 0
		});
	});

	it('counts the roles the pipeline verified, per verdict', () => {
		const roles = [
			coverage('a', 'current', 'passed', roleRun('ok', 'finding', ['T1'])),
			coverage('b', 'incomplete', '', roleRun('ok')),
			coverage('c', 'current', 'passed', roleRun('failing')),
			coverage('d', 'current', 'passed', roleRun('not_run')),
			coverage('e', 'stale', 'passed', roleRun('ok'))
		];
		const counts = coverageCounts(roles);
		expect(counts.written).toBe(4);
		expect(counts.verified).toBe(3);
		expect(counts.verdicts).toEqual({ passed: 1, finding: 1, failing: 1, blocked: 0 });
	});

	it('counts the actions saved without a review', () => {
		const roles = [
			{ ...coverage('a', 'current', 'passed'), unreviewed: true },
			{ ...coverage('b', 'current', 'finding'), unreviewed: true, discard_restores: true },
			coverage('c', 'current', 'passed')
		];
		expect(coverageCounts(roles).unreviewed).toBe(2);
	});
});

describe('percent', () => {
	it('rounds the percentage', () => {
		expect(percent(2, 3)).toBe(67);
	});

	it('is 0 without roles', () => {
		expect(percent(0, 0)).toBe(0);
	});
});

/** A role whose action was saved after the last run: the run stays, the verdict is the agent's. */
function savedAfterRun(role: FcafRoleCoverage): FcafRoleCoverage {
	return { ...role, verdict: role.result, verdict_source: role.result ? 'authoring' : '' };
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
