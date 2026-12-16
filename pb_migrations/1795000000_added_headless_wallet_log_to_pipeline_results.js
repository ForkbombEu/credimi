/// <reference path="../pb_data/types.d.ts" />
migrate((app) => {
  const collection = app.findCollectionByNameOrId("pbc_2980015441")

  // add field: the Credimi Headless Wallet exchange log of the run
  collection.fields.add(new Field({
    "hidden": false,
    "id": "file_headless_wallet_log",
    "maxSelect": 1,
    "maxSize": 52428800,
    "mimeTypes": ["application/json"],
    "name": "headless_wallet_log",
    "presentable": false,
    "protected": false,
    "required": false,
    "system": false,
    "thumbs": [],
    "type": "file"
  }))

  return app.save(collection)
}, (app) => {
  const collection = app.findCollectionByNameOrId("pbc_2980015441")

  // remove field
  collection.fields.removeById("file_headless_wallet_log")

  return app.save(collection)
})
