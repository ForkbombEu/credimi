/// <reference path="../pb_data/types.d.ts" />
// Claude linked billing: the link of an organization to its Claude
// organization (hidden fields only Credimi writes, see
// registerOrganizationProtectedFieldsHooks), whether a runner accepts linked
// sessions and runs without its own model key (reported by the runner,
// guarded as the other agent settings), and the ledger of billed model calls
// (superusers and Credimi only).
//
// Every step is idempotent.
const organizationsId = "aako88kt3br4npt";
const runnersId = "pbc_500646217";
const usageId = "pbc_1795000000";

const organizationFields = [
  {
    "autogeneratePattern": "",
    "hidden": true,
    "id": "text1795000010",
    "max": 0,
    "min": 0,
    "name": "claude_user_profile_id",
    "pattern": "",
    "presentable": false,
    "primaryKey": false,
    "required": false,
    "system": false,
    "type": "text"
  },
  {
    "autogeneratePattern": "",
    "hidden": true,
    "id": "text1795000011",
    "max": 0,
    "min": 0,
    "name": "claude_connection_id",
    "pattern": "",
    "presentable": false,
    "primaryKey": false,
    "required": false,
    "system": false,
    "type": "text"
  },
  {
    "hidden": true,
    "id": "select1795000012",
    "maxSelect": 1,
    "name": "claude_link_status",
    "presentable": false,
    "required": false,
    "system": false,
    "type": "select",
    "values": ["linked", "unlinked", "error"]
  },
  {
    "cascadeDelete": false,
    "collectionId": "_pb_users_auth_",
    "hidden": true,
    "id": "relation1795000013",
    "maxSelect": 1,
    "minSelect": 0,
    "name": "claude_linked_by",
    "presentable": false,
    "required": false,
    "system": false,
    "type": "relation"
  },
  {
    "hidden": true,
    "id": "date1795000014",
    "max": "",
    "min": "",
    "name": "claude_linked_at",
    "presentable": false,
    "required": false,
    "system": false,
    "type": "date"
  },
  {
    "autogeneratePattern": "",
    "hidden": true,
    "id": "text1795000015",
    "max": 0,
    "min": 0,
    "name": "claude_link_error",
    "pattern": "",
    "presentable": false,
    "primaryKey": false,
    "required": false,
    "system": false,
    "type": "text"
  },
  {
    "hidden": true,
    "id": "number1795000016",
    "max": null,
    "min": 0,
    "name": "claude_daily_tokens",
    "onlyInt": true,
    "presentable": false,
    "required": false,
    "system": false,
    "type": "number"
  }
];

const boolField = (id, name) => ({
  "hidden": false,
  "id": id,
  "name": name,
  "presentable": false,
  "required": false,
  "system": false,
  "type": "bool"
});

const runnerFields = [
  boolField("bool1795000001", "agent_linked_billing"),
  boolField("bool1795000002", "agent_no_runner_key"),
];

const guard = (name) => `@request.body.${name}:isset = false &&\n`;

const numberField = (id, name) => ({
  "hidden": false,
  "id": id,
  "max": null,
  "min": 0,
  "name": name,
  "onlyInt": true,
  "presentable": false,
  "required": false,
  "system": false,
  "type": "number"
});

const textField = (id, name, required) => ({
  "autogeneratePattern": "",
  "hidden": false,
  "id": id,
  "max": 0,
  "min": 0,
  "name": name,
  "pattern": "",
  "presentable": false,
  "primaryKey": false,
  "required": required,
  "system": false,
  "type": "text"
});

const relationField = (id, name, collectionId, required, cascadeDelete) => ({
  "cascadeDelete": cascadeDelete,
  "collectionId": collectionId,
  "hidden": false,
  "id": id,
  "maxSelect": 1,
  "minSelect": 0,
  "name": name,
  "presentable": false,
  "required": required,
  "system": false,
  "type": "relation"
});

migrate((app) => {
  const organizations = app.findCollectionByNameOrId(organizationsId);
  for (const field of organizationFields) {
    if (!organizations.fields.getByName(field.name)) {
      organizations.fields.addAt(999, new Field(field));
    }
  }
  app.save(organizations);

  const runners = app.findCollectionByNameOrId(runnersId);
  for (const field of runnerFields) {
    if (!runners.fields.getByName(field.name)) {
      runners.fields.addAt(999, new Field(field));
    }
    for (const rule of ["createRule", "updateRule"]) {
      if (!runners[rule].includes(`@request.body.${field.name}:isset = false`)) {
        runners[rule] = guard(field.name) + runners[rule];
      }
    }
  }
  app.save(runners);

  try {
    app.findCollectionByNameOrId(usageId);
    return;
  } catch (_) {}

  const usage = new Collection({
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
      relationField("relation1795000020", "organization", organizationsId, true, true),
      textField("text1795000021", "session_id", true),
      relationField("relation1795000022", "actor", "_pb_users_auth_", false, false),
      relationField("relation1795000023", "runner", runnersId, false, false),
      textField("text1795000024", "model", false),
      numberField("number1795000025", "input_tokens"),
      numberField("number1795000026", "output_tokens"),
      numberField("number1795000027", "cache_creation_input_tokens"),
      numberField("number1795000028", "cache_read_input_tokens"),
      numberField("number1795000029", "total_tokens"),
      textField("text1795000030", "request_id", false),
      {
        "hidden": false,
        "id": "autodate2990389176",
        "name": "created",
        "onCreate": true,
        "onUpdate": false,
        "presentable": false,
        "system": false,
        "type": "autodate"
      }
    ],
    "id": usageId,
    "indexes": [
      "CREATE INDEX `idx_claude_usage_org_created` ON `claude_billing_usage` (`organization`, `created`)",
      "CREATE INDEX `idx_claude_usage_session` ON `claude_billing_usage` (`session_id`)"
    ],
    "listRule": null,
    "name": "claude_billing_usage",
    "system": false,
    "type": "base",
    "updateRule": null,
    "viewRule": null
  });

  return app.save(usage);
}, (app) => {
  try {
    app.delete(app.findCollectionByNameOrId(usageId));
  } catch (_) {}

  const runners = app.findCollectionByNameOrId(runnersId);
  for (const field of runnerFields) {
    runners.fields.removeByName(field.name);
    for (const rule of ["createRule", "updateRule"]) {
      runners[rule] = runners[rule].split(guard(field.name)).join("");
    }
  }
  app.save(runners);

  const organizations = app.findCollectionByNameOrId(organizationsId);
  for (const field of organizationFields) {
    organizations.fields.removeByName(field.name);
  }
  return app.save(organizations);
})
