// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

export type DeviceRecord = {
	name: string;
	path: string;
	runnerId?: string;
	runnerName?: string;
	description?: string;
	isOwned: boolean;
	isPublished: boolean;
	isOnline: boolean;
	/** Whether `isOnline` is current without the device catalog; the catalog decides otherwise. */
	statusKnown?: boolean;
	url?: string;
	type?: string;
	/** Runs on the device's semaphore, running or waiting: the runs a new run waits for. */
	runsAhead?: number;
	/** android or ios: the platform the server says the device's type runs authoring and FCAF on; absent for others. */
	platform?: string;
	unavailableReason?: string;
};
