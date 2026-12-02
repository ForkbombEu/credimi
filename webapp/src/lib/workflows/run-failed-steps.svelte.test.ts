// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import RunFailedSteps from './run-failed-steps.svelte';

describe('RunFailedSteps', () => {
	it('lists each failed step with its cause, command and output', async () => {
		const screen = render(RunFailedSteps, {
			steps: [
				{
					step_id: 'verify',
					code: 'CRE301',
					cause: 'Command execution failed',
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

		await expect.element(screen.getByText('2 steps failed:')).toBeInTheDocument();
		const items = screen.getByTestId('run-failed-step');
		expect(items.elements()).toHaveLength(2);

		const verify = items.nth(0);
		await expect.element(verify.getByText('verify', { exact: true })).toBeInTheDocument();
		await expect.element(verify.getByText('Command execution failed')).toBeInTheDocument();
		await expect.element(verify.getByText('Stopped at:')).toBeInTheDocument();
		await expect
			.element(verify.getByText('Tap on "Share"', { exact: true }))
			.toBeInTheDocument();
		await expect.element(verify.getByText('Show output')).toBeInTheDocument();
		const output = verify.element().querySelector('details');
		expect(output).not.toBeNull();
		expect(output!.hasAttribute('open')).toBe(false);
		await expect.element(verify.getByText('CRE301', { exact: true })).toBeInTheDocument();

		const notify = items.nth(1);
		await expect.element(notify.getByText('notify', { exact: true })).toBeInTheDocument();
		await expect
			.element(
				notify.getByText('StepCI checks failed: One or more StepCI assertions failed.')
			)
			.toBeInTheDocument();
		expect(notify.getByText('Stopped at:').elements()).toHaveLength(0);
		expect(notify.getByText('Show output').elements()).toHaveLength(0);
	});

	it('names a single failed step', async () => {
		const screen = render(RunFailedSteps, {
			steps: [{ step_id: 'verify', code: 'CRE301', cause: 'Command execution failed' }]
		});

		await expect.element(screen.getByText('1 step failed:')).toBeInTheDocument();
	});

	it('counts every failed step when the list is capped', async () => {
		const screen = render(RunFailedSteps, {
			steps: [
				{ step_id: 'a', code: 'CRE301', cause: 'Command execution failed' },
				{ step_id: 'b', code: 'CRE301', cause: 'Command execution failed' }
			],
			total: 60
		});

		await expect.element(screen.getByText('60 steps failed:')).toBeInTheDocument();
		await expect.element(screen.getByText('Showing the first 2 of 60')).toBeInTheDocument();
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
