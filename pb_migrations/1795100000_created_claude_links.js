/// <reference path="../pb_data/types.d.ts" />
// Claude linked billing. `claude_links` holds, per organization, the Anthropic
// user profile that represents it and, while linked, the connection and its
// refresh token: superusers only, since organization records are returned
// whole to every member. `mobile_runners.agent_linked_billing` says whether
// the runner's agent can call Anthropic with an organization's own token;
// only Credimi writes it (runner registration and lifecycle).
const runnersId = "pbc_500646217";
const organizationsId = "aako88kt3br4npt";
const linkedBillingField = "agent_linked_billing";

const guard = `@request.body.${linkedBillingField}:isset = false &&\n`;
const ruleNames = ["createRule", "updateRule"];

const textField = (id, name, hidden) => ({
  "autogeneratePattern": "",
  "hidden": hidden,
  "id": id,
  "max": 0,
  "min": 0,
  "name": name,
  "pattern": "",
  "presentable": false,
  "primaryKey": false,
  "required": false,
  "system": false,
  "type": "text"
});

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
        "collectionId": organizationsId,
        "hidden": false,
        "id": "relation1795100001",
        "maxSelect": 1,
        "minSelect": 0,
        "name": "organization",
        "presentable": false,
        "required": true,
        "system": false,
        "type": "relation"
      },
      textField("text1795100002", "profile_id", false),
      textField("text1795100003", "connection_id", false),
      textField("text1795100004", "refresh_token", true),
      {
        "cascadeDelete": false,
        "collectionId": "_pb_users_auth_",
        "hidden": false,
        "id": "relation1795100005",
        "maxSelect": 1,
        "minSelect": 0,
        "name": "linked_by",
        "presentable": false,
        "required": false,
        "system": false,
        "type": "relation"
      },
      {
        "hidden": false,
        "id": "date1795100006",
        "max": "",
        "min": "",
        "name": "linked_at",
        "presentable": false,
        "required": false,
        "system": false,
        "type": "date"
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
    "id": "pbc_1795100000",
    "indexes": [
      "CREATE UNIQUE INDEX `idx_claude_links_organization` ON `claude_links` (`organization`)"
    ],
    "listRule": null,
    "name": "claude_links",
    "system": false,
    "type": "base",
    "updateRule": null,
    "viewRule": null
  });
  app.save(collection);

  const runners = app.findCollectionByNameOrId(runnersId);
  runners.fields.addAt(999, new Field({
    "hidden": false,
    "id": "bool1795100007",
    "name": linkedBillingField,
    "presentable": false,
    "required": false,
    "system": false,
    "type": "bool"
  }));
  for (const rule of ruleNames) {
    runners[rule] = guard + runners[rule];
  }
  return app.save(runners);
}, (app) => {
  const runners = app.findCollectionByNameOrId(runnersId);
  runners.fields.removeByName(linkedBillingField);
  for (const rule of ruleNames) {
    runners[rule] = runners[rule].split(guard).join("");
  }
  app.save(runners);

  return app.delete(app.findCollectionByNameOrId("pbc_1795100000"));
})
