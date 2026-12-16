// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { PageSeo } from '$lib/seo';

import fm from 'front-matter';
import { marked } from 'marked';
import slugify from 'slugify';

import { createMarkdownRenderer } from '@/components/ui-custom/markdown-renderer';

const files = import.meta.glob<string>('./legal/*.md', {
	eager: true,
	query: '?raw',
	import: 'default'
});

const documents = Object.entries(files).map(([file, source]) => {
	const { attributes, body } = fm<{ title: string; description: string }>(source);
	const seo = { ...attributes, locales: ['en'] } satisfies PageSeo;
	const headings: { id: string; text: string }[] = [];
	const renderer = createMarkdownRenderer({ scroll: true });
	renderer.heading = function ({ depth, text, tokens }) {
		const id = slugify(text, { lower: true, strict: true });
		if (depth <= 3) headings.push({ id, text });
		return `<h${depth} id="${id}"><a href="#${id}">${this.parser.parseInline(tokens)}</a></h${depth}>`;
	};
	const html = marked.parse(body, { async: false, renderer });
	return { path: file.slice(1, -'.md'.length), page: { seo, headings, html } };
});

export const legalPages = documents.map(({ path, page }) => ({ path, ...page.seo }));

export function getLegalPage(slug: string) {
	return documents.find(({ path }) => path === `/legal/${slug}`)?.page;
}
