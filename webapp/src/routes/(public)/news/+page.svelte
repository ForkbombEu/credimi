<!--
SPDX-FileCopyrightText: 2025 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

<script lang="ts">
	import EditorialNews from '$lib/layout/editorial-news.svelte';
	import NewsCard from '$lib/layout/newsCard.svelte';
	import PageContent from '$lib/layout/pageContent.svelte';
	import PageGrid from '$lib/layout/pageGrid.svelte';
	import PageTop from '$lib/layout/pageTop.svelte';

	import { CollectionManager } from '@/collections-components';
	import T from '@/components/ui-custom/t.svelte';
	import { m } from '@/i18n';

	const { data } = $props();
</script>

<PageTop>
	<T tag="h1">{m.News()}</T>
</PageTop>

<PageContent class="bg-secondary">
	<h2 class="mb-6 text-2xl font-bold text-primary">{m.home_latest_news()}</h2>
	<EditorialNews articles={data.news} />
</PageContent>

<CollectionManager
	collection="news"
	queryOptions={{
		searchFields: ['title', 'summary', 'news'],
		perPage: 20,
		sort: ['created', 'DESC']
	}}
>
	{#snippet top({ Search })}
		<PageContent contentClass="space-y-4">
			<T tag="h2">{m.news_digest()}</T>
			<T tag="p">{m.news_description()}</T>

			<div class="flex items-center gap-2">
				<Search class="border-primary bg-secondary" containerClass="grow" />
			</div>
		</PageContent>
	{/snippet}

	{#snippet contentWrapper(children)}
		<PageContent class="grow bg-secondary">
			{@render children()}
		</PageContent>
	{/snippet}

	{#snippet records({ records })}
		<PageGrid class="gap-4 lg:grid-cols-1">
			{#each records as record (record.id)}
				<NewsCard news={record} />
			{/each}
		</PageGrid>
	{/snippet}
</CollectionManager>
