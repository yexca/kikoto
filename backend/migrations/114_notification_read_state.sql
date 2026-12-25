-- What the header bell needs to tell new messages from seen ones and to show
-- one request as one message.
--
-- sequence orders an account's messages by when each became one: it is 0 while
-- the run is pending and takes the account's next number whenever the run ends
-- or the message is written again. read_at is when the account saw that
-- message; a new outcome clears it. batch_key is shared by every run one
-- request queued, and empty for older rows and for news no request asked for.
-- item_count is how many works a message is about, 0 when it is not known.
ALTER TABLE workflow_notification ADD COLUMN sequence INTEGER NOT NULL DEFAULT 0;
ALTER TABLE workflow_notification ADD COLUMN read_at TEXT;
ALTER TABLE workflow_notification ADD COLUMN batch_key TEXT NOT NULL DEFAULT '';
ALTER TABLE workflow_notification ADD COLUMN item_count INTEGER NOT NULL DEFAULT 0;

UPDATE workflow_notification SET sequence = id WHERE sequence = 0 AND status != 'pending';

CREATE INDEX idx_workflow_notification_user_sequence
  ON workflow_notification(user_id, sequence DESC);
CREATE INDEX idx_workflow_notification_batch
  ON workflow_notification(batch_key, user_id) WHERE batch_key != '';
