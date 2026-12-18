// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { expect, it } from 'vitest';

import { getLegalPage } from './legal.server';

it.each(['privacy-policy', 'terms-and-conditions'])(
	'links each %s section to a unique heading',
	(slug) => {
		const { headings, html } = getLegalPage(slug)!;
		const ids = Array.from(html.matchAll(/<h[2-4] id="([^"]+)"/g), (match) => match[1]);
		expect(new Set(ids).size).toBe(ids.length);
		expect(headings).toContainEqual({ text: '1. Introduction', id: '1-introduction' });
		for (const { id } of headings) expect(ids).toContain(id);
	}
);
