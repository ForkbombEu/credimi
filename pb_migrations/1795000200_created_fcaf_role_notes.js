/// <reference path="../pb_data/types.d.ts" />
migrate((app) => {
  const collection = new Collection({
    "createRule": null,
    "deleteRule": null,
    "fields": [
      {
        "autogeneratePattern": "[a-z0-9]{15}",
        "hidden": false,
        "id": "text3208210256",
        "max": 15,
        "min": 15,
        "name": "id",
        "pattern": "^[a-z0-9]+$",
        "presentable": false,
        "primaryKey": true,
        "required": true,
        "system": true,
        "type": "text"
      },
      {
        "cascadeDelete": true,
        "collectionId": "aako88kt3br4npt",
        "hidden": false,
        "id": "relation3479234172",
        "maxSelect": 1,
        "minSelect": 0,
        "name": "owner",
        "presentable": false,
        "required": true,
        "system": false,
        "type": "relation"
      },
      {
        "cascadeDelete": true,
        "collectionId": "pbc_120182150",
        "hidden": false,
        "id": "relation2087227935",
        "maxSelect": 1,
        "minSelect": 0,
        "name": "wallet",
        "presentable": false,
        "required": true,
        "system": false,
        "type": "relation"
      },
      {
        "autogeneratePattern": "",
        "hidden": false,
        "id": "text1466534506",
        "max": 0,
        "min": 0,
        "name": "role",
        "pattern": "",
        "presentable": false,
        "primaryKey": false,
        "required": true,
        "system": false,
        "type": "text"
      },
      {
        "autogeneratePattern": "",
        "hidden": false,
        "id": "text3065852031",
        "max": 2000,
        "min": 0,
        "name": "note",
        "pattern": "",
        "presentable": false,
        "primaryKey": false,
        "required": true,
        "system": false,
        "type": "text"
      },
      {
        "hidden": false,
        "id": "autodate2990389176",
        "name": "created",
        "onCreate": true,
        "onUpdate": false,
        "presentable": false,
        "system": false,
        "type": "autodate"
      },
      {
        "hidden": false,
        "id": "autodate3332085495",
        "name": "updated",
        "onCreate": true,
        "onUpdate": true,
        "presentable": false,
        "system": false,
        "type": "autodate"
      }
    ],
    "id": "pbc_3826914211",
    "indexes": [
      "CREATE UNIQUE INDEX `idx_fcaf_role_notes_owner_wallet_role` ON `fcaf_role_notes` (`owner`, `wallet`, `role`)"
    ],
    "listRule": null,
    "name": "fcaf_role_notes",
    "system": false,
    "type": "base",
    "updateRule": null,
    "viewRule": null
  });

  app.save(collection);

  // The agent's notes so far live in the provenance of the action named after
  // its FCAF role: keep the newest per owner, wallet and role.
  app.db()
    .newQuery(
      `
    INSERT INTO fcaf_role_notes (id, owner, wallet, role, note, created, updated)
    WITH provenance AS (
      SELECT owner, wallet, name, updated,
             CASE WHEN json_valid(authoring_provenance) THEN authoring_provenance ELSE '{}' END AS p
      FROM wallet_actions
    ),
    notes AS (
      SELECT owner, wallet,
             json_extract(p, '$.fcaf_role') AS role,
             json_extract(p, '$.fcaf_result.note') AS note,
             ROW_NUMBER() OVER (
               PARTITION BY owner, wallet, json_extract(p, '$.fcaf_role')
               ORDER BY json_extract(p, '$.saved_at') DESC, updated DESC
             ) AS newest
      FROM provenance
      WHERE name = json_extract(p, '$.fcaf_role')
        AND coalesce(json_extract(p, '$.fcaf_result.note'), '') != ''
    )
    SELECT substr(lower(hex(randomblob(8))), 1, 15), owner, wallet, role, note,
           strftime('%Y-%m-%d %H:%M:%fZ', 'now'), strftime('%Y-%m-%d %H:%M:%fZ', 'now')
    FROM notes
    WHERE newest = 1
  `,
    )
    .execute();
}, (app) => {
  const collection = app.findCollectionByNameOrId("pbc_3826914211");

  return app.delete(collection);
})
