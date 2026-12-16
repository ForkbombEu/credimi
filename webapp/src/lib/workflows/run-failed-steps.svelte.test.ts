// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import RunFailedSteps from './run-failed-steps.svelte';

describe('RunFailedSteps', () => {
	it('shows one line and keeps the steps collapsed', async () => {
		const screen = render(RunFailedSteps, {
			steps: [{ step_id: 'verify', code: 'CRE301', cause: 'Command execution failed' }]
		});

		await expect.element(screen.getByText('1 step failed:')).toBeVisible();
		await expect.element(screen.getByText('Show the failed steps')).toBeVisible();
		const list = screen.container.querySelector('details');
		expect(list).not.toBeNull();
		expect(list!.hasAttribute('open')).toBe(false);
		await expect.element(screen.getByText('verify', { exact: true })).not.toBeVisible();
	});

	it('lists each step on one line: where it stopped, else its cause', async () => {
		const screen = render(RunFailedSteps, {
			steps: [
				{
					step_id: 'verify',
					code: 'CRE301',
					cause: 'Command execution failed: Maestro flow failed.',
					failed_command: 'Tap on "Share"',
					output_tail: 'Tap on "Share"... FAILED'
				},
				{
					step_id: 'notify',
					code: 'CRE302',
					cause: 'StepCI checks failed: One or more StepCI assertions failed.'
				}
			]
		});

		await screen.getByText('Show the failed steps').click();
		await expect.element(screen.getByText('2 steps failed:')).toBeVisible();
		const items = screen.getByTestId('run-failed-step');
		expect(items.elements()).toHaveLength(2);

		const verify = items.nth(0);
		await expect.element(verify.getByText('verify', { exact: true })).toBeVisible();
		await expect.element(verify.getByText('Tap on "Share"', { exact: true })).toBeVisible();
		expect(verify.getByText(/Maestro flow failed/).elements()).toHaveLength(0);
		expect(verify.getByText('CRE301').elements()).toHaveLength(0);
		const output = verify.element().querySelector('details');
		expect(output).not.toBeNull();
		expect(output!.hasAttribute('open')).toBe(false);

		const notify = items.nth(1);
		await expect
			.element(
				notify.getByText(/StepCI checks failed: One or more StepCI assertions failed\./)
			)
			.toBeVisible();
		expect(notify.getByText('Stopped at:').elements()).toHaveLength(0);
		expect(notify.getByText('Show output').elements()).toHaveLength(0);
	});

	it('counts every failed step when the list is capped', async () => {
		const screen = render(RunFailedSteps, {
			steps: [
				{ step_id: 'a', code: 'CRE301', cause: 'Command execution failed' },
				{ step_id: 'b', code: 'CRE301', cause: 'Command execution failed' }
			],
			total: 60
		});

		await expect.element(screen.getByText('60 steps failed:')).toBeVisible();
		await screen.getByText('Show the failed steps').click();
		await expect.element(screen.getByText('Showing the first 2 of 60')).toBeVisible();
	});

	it('does not mention a cap when every step is listed', async () => {
		const screen = render(RunFailedSteps, {
			steps: [{ step_id: 'a', code: 'CRE301', cause: 'Command execution failed' }],
			total: 1
		});

		await expect.element(screen.getByText('1 step failed:')).toBeInTheDocument();
		expect(screen.getByText(/Showing the first/).elements()).toHaveLength(0);
	});
});
