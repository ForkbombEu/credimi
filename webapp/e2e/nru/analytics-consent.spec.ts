// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { expect, test } from '@playwright/test';

const consentKey = 'credimi-analytics-consent';

test('analytics withdrawal updates both tabs without reloading', async ({ context, page }) => {
	await context.route('https://matomo.dyne.org/matomo.js', (route) =>
		route.fulfill({
			contentType: 'application/javascript',
			body: `
				let consent = false;
				let pageViewPending = false;
				const tab = new URLSearchParams(location.search).get('tab');
				const track = () => document.cookie = '_pk_id.12.' + tab + '=visitor; Path=/';
				const run = ([command]) => {
					if (command === 'trackPageView') {
						if (consent) track();
						else pageViewPending = true;
					}
					if (command === 'setConsentGiven') {
						consent = true;
						if (pageViewPending) track();
						pageViewPending = false;
					}
					if (command === 'forgetConsentGiven') consent = false;
					if (command === 'enableLinkTracking') {
						document.body.addEventListener('click', (event) => {
							if (consent && event.target.closest('a')) track();
						});
					}
				};
				window._paq.forEach(run);
				window._paq = { push: (...commands) => commands.forEach(run) };
			`
		})
	);

	const other = await context.newPage();
	await Promise.all([
		page.goto('/pages/why-credimi?tab=first'),
		other.goto('/pages/why-credimi?tab=second')
	]);
	const origins = await Promise.all(
		[page, other].map((tab) => tab.evaluate(() => performance.timeOrigin))
	);
	const settings = (tab: typeof page) => tab.getByRole('button', { name: 'Analytics settings' });
	const reject = (tab: typeof page) => tab.getByRole('button', { name: 'No thanks' });
	const tracked = async () =>
		(await context.cookies()).some(({ name }) => name === '_pk_id.12.second');

	for (const withdrawal of ['reject', 'remove', 'clear'] as const) {
		if (!(await reject(page).isVisible())) await settings(page).click();
		await page.getByRole('button', { name: 'Accept analytics' }).click();
		await expect.poll(tracked).toBe(true);
		await expect(reject(other)).toBeHidden();
		await settings(other).click();
		if (withdrawal === 'reject') {
			await settings(page).click();
			await reject(page).click();
			await expect(reject(other)).toBeHidden();
		} else {
			await other.getByRole('button', { name: 'Accept analytics' }).click();
			await page.evaluate(
				({ key, clear }) => {
					if (clear) localStorage.clear();
					else localStorage.removeItem(key);
				},
				{ key: consentKey, clear: withdrawal === 'clear' }
			);
			await expect(reject(other)).toBeVisible();
		}
		await expect.poll(tracked).toBe(false);
		await other
			.locator('a[href="https://docs.credimi.io/legal/privacy-policy/"]')
			.first()
			.evaluate((link) => {
				link.addEventListener('click', (event) => event.preventDefault(), { once: true });
				(link as HTMLAnchorElement).click();
			});
		await expect.poll(tracked).toBe(false);
		expect(await other.evaluate((key) => localStorage.getItem(key), consentKey)).toBe(
			withdrawal === 'reject' ? 'reject' : null
		);
		expect(
			await Promise.all(
				[page, other].map((tab) => tab.evaluate(() => performance.timeOrigin))
			)
		).toEqual(origins);
	}
});
