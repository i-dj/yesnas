-- User permissions now work as: unset ones follow the group, set ones follow the user.
-- Previously stored false, 0 and empty lists meant no extra grant, which now simply means follow the group; removing them leaves the effective permissions unchanged.
UPDATE users SET perms = perms - 'ssh' WHERE perms->'ssh' = 'false';
UPDATE users SET perms = perms - 'remote' WHERE perms->'remote' = 'false';
UPDATE users SET perms = perms - 'data' WHERE perms->'data' = '[]' OR perms->'data' = 'null';
UPDATE users SET perms = jsonb_set(perms, '{apps}', COALESCE((SELECT jsonb_object_agg(k, v) FROM jsonb_each(perms->'apps') AS e(k, v) WHERE v::int > 0), '{}'::jsonb))
	WHERE jsonb_typeof(perms->'apps') = 'object';
UPDATE users SET perms = perms - 'apps' WHERE perms->'apps' = '{}';
