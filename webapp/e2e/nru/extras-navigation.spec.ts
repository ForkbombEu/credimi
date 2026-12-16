// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { expect, test } from '@playwright/test';

const tools = [
	['EUDI test issuer/verifier', 'test-issuer-verifier'],
	['EUDI headless wallet', 'headless-wallet'],
	['Issuer and verifier inspector', 'capture-issuer-verifier'],
	['Trusted list inspector', 'trust-inspector'],
	['Trusted list manager (LoTE)', 'lote'],
	['Token status list', 'tsl'],
	['Attestation rulebook', 'attestbook'],
	['Atlas', 'atlas']
];

for (const width of [1440, 768, 390]) {
	test(`opens every Extra directly from the menu at ${width}px`, async ({ page }) => {
		await page.setViewportSize({ width, height: 844 });
		await page.goto('/pages/guides', { waitUntil: 'networkidle' });
		await expect(page.getByText('Credimi', { exact: true })).toBeVisible();
		if (width < 1024) await page.getByRole('button', { name: 'Menu', exact: true }).click();
		await expect(page.getByRole('link', { name: 'Guides', exact: true })).toHaveAttribute(
			'aria-current',
			'page'
		);
		const trigger =
			width < 1024
				? page.getByRole('dialog').getByText('Extras', { exact: true })
				: page.getByRole('button', { name: 'Extras', exact: true });
		await trigger.click();
		const menu = page.getByTestId('extras-menu');
		await expect(menu.getByRole('heading')).toHaveText([
			'EUDI component debugging',
			'EUDI component analysis',
			'EUDI test infrastructure',
			'EUDI standards and directives'
		]);
		const links = menu.getByRole('link');
		await expect(links).toHaveCount(tools.length);
		for (const [i, [name, host]] of tools.entries()) {
			const link = links.nth(i);
			await expect(link).toContainText(name);
			await expect(link).toHaveAccessibleName(/\.$/);
			await expect(link).toHaveAttribute('href', `https://${host}.credimi.io/`);
			await expect(link).toHaveAttribute('target', '_blank');
		}
		await links.last().scrollIntoViewIfNeeded();
		await expect(links.last()).toBeInViewport();
		expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
		if (width === 1440) {
			await trigger.press('ArrowDown');
			await expect(links.first()).toBeFocused();
			await page.keyboard.press('Escape');
			await expect(menu).toBeHidden();
			await expect(trigger).toBeFocused();
			await page.getByRole('link', { name: 'Help', exact: true }).hover();
			await trigger.hover();
			await expect(menu).toBeVisible();
		}

		const toolUrl = 'https://test-issuer-verifier.credimi.io/';
		await page.context().route(toolUrl, (route) => route.fulfill({ body: 'Test issuer' }));
		const popup = page.waitForEvent('popup');
		await links.first().press('Enter');
		const tool = await popup;
		await expect(tool).toHaveURL(toolUrl);
		await tool.close();
		await expect(page).toHaveURL(/\/pages\/guides$/);
	});
}

test('keeps existing Extras bookmarks on the functional links, separate from legal links', async ({
	page
}) => {
	await page.goto('/pages/extras');
	await expect(page).toHaveURL(/\/pages\/guides#extras$/);
	const extras = page.locator('#extras');
	await expect(extras).toBeInViewport();
	for (const [name, host] of tools) {
		await expect(extras.getByRole('link', { name, exact: true })).toHaveAttribute(
			'href',
			`https://${host}.credimi.io/`
		);
	}
	const legal = page.getByRole('contentinfo');
	await expect(
		legal.getByRole('link', { name: 'Proudly developed by Forkbomb BV' })
	).toHaveAttribute('href', 'https://forkbomb.solutions/');
	await expect(legal.getByRole('link', { name: 'Terms and conditions' })).toHaveAttribute(
		'href',
		'/legal/terms-and-conditions'
	);
	await expect(legal.getByRole('link', { name: 'Legal & privacy' })).toHaveAttribute(
		'href',
		'/legal/privacy-policy'
	);
});

test('opens editorial news without the external digest and returns to the archive', async ({
	page
}) => {
	await page.goto('/pages/guides', { waitUntil: 'networkidle' });
	await page.getByRole('link', { name: 'News', exact: true }).first().click();
	await expect(page).toHaveURL(/\/news$/);
	const title = 'How Credimi implements FCAF conformance testing';
	await page.getByRole('link', { name: title }).click();
	await expect(page.getByRole('heading', { level: 1 })).toHaveText(title);
	await page.getByRole('main').getByRole('link', { name: 'News', exact: true }).click();
	await expect(page).toHaveURL(/\/news$/);
});

test('refreshes service status without reloading the page', async ({ page }) => {
	await page.clock.install();
	let status = 'up';
	await page.route('**/status.json', (route) => route.fulfill({ json: status }));
	await page.goto('/pages/guides');
	await expect(page.getByRole('link', { name: 'All systems operational' })).toBeVisible();

	status = 'degraded';
	await page.clock.fastForward(60_000);
	await expect(page.getByRole('link', { name: 'Some systems are down' })).toBeVisible();
});
