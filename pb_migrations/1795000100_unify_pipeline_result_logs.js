/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const collection = app.findCollectionByNameOrId("pipeline_results")
  // The earlier draft of the headless wallet step shipped only in development.
  const hasWallet = !!collection.fields.getByName("headless_wallet_log")
  collection.fields.add(new Field({
    type: "file",
    id: "file_pipeline_logs",
    name: "logs",
    maxSelect: 199, // 99 Android, 99 iOS and one wallet log
    maxSize: 524288000,
  }))
  app.save(collection)

  // PocketBase stores files under collection/record/filename. Copy references
  // directly: clearing a file field via a record save would delete the files.
  const wallet = hasWallet ? "headless_wallet_log" : "''"
  app.db().newQuery(`
    UPDATE pipeline_results SET logs = (
      SELECT json_group_array(value) FROM (
        SELECT value FROM json_each(logcats)
        UNION ALL SELECT value FROM json_each(ios_logstreams)
        UNION ALL SELECT ${wallet} WHERE ${wallet} != ''
      )
    )
  `).execute()

  const check = new DynamicModel({ mismatches: 0 })
  app.db().newQuery(`
    SELECT count(*) AS mismatches FROM pipeline_results
    WHERE json_array_length(logs) != json_array_length(logcats)
      + json_array_length(ios_logstreams) + (${wallet} != '')
  `).one(check)
  if (check.mismatches) throw new Error("Pipeline log count changed during migration")

  collection.fields.removeByName("logcats")
  collection.fields.removeByName("ios_logstreams")
  if (hasWallet) collection.fields.removeByName("headless_wallet_log")
  app.save(collection)
}, () => {
  // Android and iOS filenames don't encode the platform.
  throw new Error("Restore a backup to recover platform-specific pipeline log fields")
})
