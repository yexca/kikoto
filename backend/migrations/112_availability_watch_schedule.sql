-- Availability Watch checks on a schedule of its own. It takes over the
-- interval and the next run of the subscription refresh, which checked the
-- watch, and is on when that schedule was on and included the watch.
INSERT INTO workflow_trigger (workflow_definition_id, trigger_type, display_name, enabled, schedule_json, config_json, next_run_at)
SELECT watch.id, 'schedule', 'Availability Watch', refresh.enabled AND refresh.checked_watch, refresh.schedule_json, '{}',
  CASE WHEN refresh.enabled AND refresh.checked_watch THEN refresh.next_run_at END
FROM workflow_definition AS watch
CROSS JOIN (
  SELECT trigger.enabled, trigger.schedule_json, trigger.next_run_at,
    CASE WHEN json_valid(trigger.config_json) THEN COALESCE(json_extract(trigger.config_json, '$.availabilityWatch'), 0) = 1 ELSE 0 END AS checked_watch
  FROM workflow_trigger AS trigger
  INNER JOIN workflow_definition AS definition ON definition.id = trigger.workflow_definition_id
  WHERE definition.code = 'creator_subscription_refresh' AND trigger.trigger_type = 'schedule'
  ORDER BY trigger.id
  LIMIT 1
) AS refresh
WHERE watch.code = 'availability_watch'
  AND NOT EXISTS (SELECT 1 FROM workflow_trigger AS existing WHERE existing.workflow_definition_id = watch.id);

UPDATE workflow_trigger
SET config_json = '{}'
WHERE workflow_definition_id IN (SELECT id FROM workflow_definition WHERE code = 'creator_subscription_refresh');
