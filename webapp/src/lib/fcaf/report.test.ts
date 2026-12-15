// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';

import {
	groupExecutedTests,
	prepareReportDisplay,
	rebaseResultFileURLs,
	screenshotsForTest,
	statusIsFailed,
	statusIsPassed,
	testMatchesSearch,
	type Report,
	type TestResult
} from './report';

describe('status helpers', () => {
	it('treats pass prefixes as passed', () => {
		expect(statusIsPassed('passed')).toBe(true);
		expect(statusIsPassed('pass')).toBe(true);
		expect(statusIsPassed('failed')).toBe(false);
	});

	it('recognizes failed statuses', () => {
		expect(statusIsFailed('failed')).toBe(true);
		expect(statusIsFailed('error')).toBe(true);
		expect(statusIsFailed('passed')).toBe(false);
	});
});

describe('screenshot helpers', () => {
	it('selects presentation screenshots assigned to the test', () => {
		const screenshots = [
			{ url: '/a.png', label: 'a', test_ids: ['other-test'] },
			{ url: '/b.png', label: 'b', test_ids: ['test-1', 'other-test'] },
			{ url: '/unassigned.png', label: 'unassigned' }
		];
		const test: TestResult = { test_id: 'test-1' };
		expect(screenshotsForTest(screenshots, test)).toEqual([{ url: '/b.png', label: 'b' }]);
	});
});

describe('rebaseResultFileURLs', () => {
	const reportUrl = 'https://credimi.io/api/files/pipeline_results/rec1/fcaf_assessment.json';

	it('rebases stored result file URLs onto the report origin and keeps other URLs', () => {
		const report: Report = {
			presentation: {
				screenshots: [
					{
						url: 'http://localhost:8090/api/files/pipeline_results/rec1/step.png',
						label: 'step',
						test_ids: ['test-1']
					},
					{ url: 'https://runner.example/shots/external.png', label: 'external' }
				]
			}
		};

		expect(rebaseResultFileURLs(report, reportUrl)).toEqual({
			presentation: {
				screenshots: [
					{
						url: 'https://credimi.io/api/files/pipeline_results/rec1/step.png',
						label: 'step',
						test_ids: ['test-1']
					},
					{ url: 'https://runner.example/shots/external.png', label: 'external' }
				]
			}
		});
	});

	it('leaves the report unchanged when the report URL is not a result file', () => {
		const report: Report = {
			presentation: {
				screenshots: [
					{
						url: 'http://localhost:8090/api/files/pipeline_results/rec1/a.png',
						label: 'a'
					}
				]
			}
		};
		expect(rebaseResultFileURLs(report, 'https://cdn.example/report.json')).toBe(report);
	});
});

describe('groupExecutedTests', () => {
	it('groups by parsed FCAF category and subgroup', () => {
		const groups = groupExecutedTests([
			{ test_id: 'WS_RP_DM_AddressData_001', status: 'passed' },
			{ test_id: 'WS_RP_DM_AddressData_002', status: 'failed' },
			{ test_id: 'WS_RP_IA_MainInteraction__003', status: 'passed' }
		]);
		expect(groups.map((g) => g.category.code)).toEqual(['DM', 'IA']);
		expect(groups[0].groups[0]).toMatchObject({
			key: 'addressdata',
			passed: 1,
			total: 2,
			rate: 50
		});
	});
});

describe('prepareReportDisplay', () => {
	const report: Report = {
		status: 'failed',
		suite: 'ws_rp',
		summary: { passed: 99, failed: 99 },
		presentation: {
			deeplink: 'openid4vp://request',
			screenshots: [
				{
					url: 'https://example.com/passed.png',
					label: 'Passed evidence',
					test_ids: ['WS_RP_DM_AddressData_Email_001']
				},
				{
					url: 'https://example.com/failed.png',
					label: 'Failed evidence',
					test_ids: ['WS_RP_IA_MainInteraction__003']
				},
				{
					url: 'https://example.com/unassigned.png',
					label: 'Unassigned evidence'
				},
				{
					url: 'https://example.com/also-unassigned.png',
					label: 'Also unassigned',
					test_ids: []
				}
			],
			summary_filters: [
				{ key: 'passed', label: 'Passed', count: 1 },
				{ key: 'failed', label: 'Failed', count: 1 }
			]
		},
		executed_tests: [
			{
				test_id: 'WS_RP_DM_AddressData_Email_001',
				title: 'Email claim',
				status: 'passed'
			},
			{
				test_id: 'WS_RP_IA_MainInteraction__003',
				title: 'Main flow',
				status: 'failed'
			}
		]
	};

	it('builds filtered display data', () => {
		const display = prepareReportDisplay(report, {
			filter: 'failed',
			searchQuery: ''
		});
		expect(display.totalTests).toBe(2);
		expect(display.passedTests).toBe(1);
		expect(display.failedTests).toBe(1);
		expect(display.filteredTests).toHaveLength(1);
		expect(display.filteredTests[0].test_id).toBe('WS_RP_IA_MainInteraction__003');
		expect(display.checkedDeeplink).toBe('openid4vp://request');
		expect(display.summaryFilters).toEqual([
			{ key: 'passed', label: 'Passed', count: 1 },
			{ key: 'failed', label: 'Failed', count: 1 }
		]);
		expect(display.allScreenshots).toEqual([
			{ url: 'https://example.com/passed.png', label: 'Passed evidence' },
			{ url: 'https://example.com/failed.png', label: 'Failed evidence' },
			{ url: 'https://example.com/unassigned.png', label: 'Unassigned evidence' },
			{ url: 'https://example.com/also-unassigned.png', label: 'Also unassigned' }
		]);
		expect(display.unassignedScreenshots).toEqual([
			{ url: 'https://example.com/unassigned.png', label: 'Unassigned evidence' },
			{ url: 'https://example.com/also-unassigned.png', label: 'Also unassigned' }
		]);
	});

	it.each([
		['all', 2, 'passed', ['passed', 'passed', 'failed', 'skipped', 'not_applicable']],
		['passed', 2, 'passed', ['passed', 'passed']],
		['failed', 1, 'failed', ['failed']],
		['skipped', 1, 'skipped', ['skipped']],
		['not_applicable', 1, 'not applicable', ['not_applicable']]
	])(
		'keeps full group totals while showing only %s tests',
		(filter, displayedCount, displayedLabel, statuses) => {
			const display = prepareReportDisplay(
				{
					executed_tests: [
						{ test_id: 'WS_RP_DM_AddressData_001', status: 'passed' },
						{ test_id: 'WS_RP_DM_AddressData_002', status: 'passed' },
						{ test_id: 'WS_RP_DM_AddressData_003', status: 'failed' },
						{ test_id: 'WS_RP_DM_AddressData_004', status: 'skipped' },
						{ test_id: 'WS_RP_DM_AddressData_005', status: 'not_applicable' }
					]
				},
				{ filter, searchQuery: '' }
			);
			const category = display.groupedCategories[0];
			const group = category.groups[0];

			expect(category).toMatchObject({
				total: 5,
				displayedCount,
				displayedLabel
			});
			expect(group).toMatchObject({
				total: 5,
				displayedCount,
				displayedLabel
			});
			expect(group.tests.map((test) => test.status)).toEqual(statuses);
		}
	);

	it('filters by search query', () => {
		expect(testMatchesSearch(report.executed_tests![0], 'email')).toBe(true);
		expect(testMatchesSearch(report.executed_tests![0], 'interaction')).toBe(false);
		const display = prepareReportDisplay(report, {
			filter: 'all',
			searchQuery: 'interaction'
		});
		expect(display.filteredTests).toHaveLength(1);
		expect(display.groupedCategories[0].category.code).toBe('IA');
	});

	it('uses exact presentation filter keys', () => {
		const display = prepareReportDisplay(
			{
				presentation: {
					summary_filters: [{ key: 'passed', label: 'Passed', count: 1 }]
				},
				executed_tests: [
					{ test_id: 'WS_RP_DM_AddressData_001', status: 'passed' },
					{ test_id: 'WS_RP_DM_AddressData_002', status: 'passed-with-warning' }
				]
			},
			{ filter: 'passed', searchQuery: '' }
		);
		expect(display.filteredTests.map((test) => test.test_id)).toEqual([
			'WS_RP_DM_AddressData_001'
		]);
	});

	it('shows no screenshots, deeplink or summary filters for a report without presentation', () => {
		const display = prepareReportDisplay(
			{ executed_tests: [{ test_id: 'WS_RP_DM_AddressData_001', status: 'passed' }] },
			{ filter: 'all', searchQuery: '' }
		);
		expect(display.allScreenshots).toEqual([]);
		expect(display.unassignedScreenshots).toEqual([]);
		expect(display.checkedDeeplink).toBeUndefined();
		expect(display.summaryFilters).toEqual([]);
	});
});
