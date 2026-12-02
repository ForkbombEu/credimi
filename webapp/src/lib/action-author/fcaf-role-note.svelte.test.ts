// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import '../../routes/layout.css';
import FcafRoleNote from './fcaf-role-note.svelte';

/** A note under 200 characters, on 3 lines, that wraps to more lines when narrow. */
const NOTE = 'The wallet showed the consent screen.\nThe action tapped Accept.\nIt then waited.';

describe('FcafRoleNote', () => {
	it('offers Show more when the clamped note overflows, also after a resize', async () => {
		const screen = await render(FcafRoleNote, { props: { note: NOTE } });
		screen.container.style.width = '600px';
		await expect.poll(() => screen.getByRole('button').query()).toBeNull();

		screen.container.style.width = '120px';
		const toggle = screen.getByRole('button', { name: 'Show more' });
		await expect.element(toggle).toBeVisible();

		await toggle.click();
		const less = screen.getByRole('button', { name: 'Show less' });
		await expect.element(less).toBeVisible();
		await less.click();
		await expect.element(screen.getByRole('button', { name: 'Show more' })).toBeVisible();
	});
});
