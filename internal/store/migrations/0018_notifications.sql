-- Company-wide switch for email reminders.
ALTER TABLE company_settings
    ADD COLUMN reminders boolean NOT NULL DEFAULT true;

-- Per-account notification preferences and reader language for emails.
-- language stays NULL until the user explicitly chooses a language from the language menu.
CREATE TABLE notification_preferences (
    user_id  uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    email    boolean NOT NULL DEFAULT true,
    language text CHECK (language IS NULL OR language <> '')
);
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON notification_preferences
    FOR EACH ROW EXECUTE FUNCTION log_change('', '', 'user_id');

-- Email delivery outbox. Written in the same transaction as the request or decision.
-- For approvalWaiting and approvalReminder, user_id is NULL and recipients are resolved
-- dynamically via approvals.People.Deciders at send time.
CREATE TABLE notification_deliveries (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind             text NOT NULL CHECK (kind IN (
                         'approvalWaiting', 'approvalReminder',
                         'requestApproved', 'requestRefused', 'deadline'
                     )),
    entity_kind      text NOT NULL DEFAULT '',
    entity_id        bigint NOT NULL DEFAULT 0,
    approval_id      bigint REFERENCES approvals ON DELETE CASCADE,
    user_id          uuid REFERENCES users ON DELETE CASCADE,
    reminder_num     integer NOT NULL DEFAULT 0,
    approval_step    integer NOT NULL DEFAULT 0,
    link             text NOT NULL DEFAULT '',
    due_at           date,
    message_token    text NOT NULL DEFAULT '',
    scheduled_for    timestamptz NOT NULL DEFAULT now(),
    first_attempt_at timestamptz,
    claimed_until    timestamptz,
    claim_token      text,
    status           text NOT NULL DEFAULT 'pending' CHECK (status IN (
                         'pending', 'sent', 'failed', 'superseded', 'skipped'
                     )),
    attempts         integer NOT NULL DEFAULT 0,
    last_error       text NOT NULL DEFAULT '',
    sent_at          timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notification_deliveries_due
    ON notification_deliveries (scheduled_for, id)
    WHERE status = 'pending';
CREATE INDEX notification_deliveries_approval
    ON notification_deliveries (approval_id)
    WHERE status = 'pending' AND approval_id IS NOT NULL;
CREATE INDEX notification_deliveries_entity
    ON notification_deliveries (entity_kind, entity_id)
    WHERE status = 'pending' AND entity_id <> 0;

-- In-app notifications for one account. A delivery shows its message once to each account,
-- however often its email is tried.
CREATE TABLE notifications (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    delivery_id bigint REFERENCES notification_deliveries ON DELETE SET NULL,
    user_id     uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN (
                    'approvalWaiting', 'requestApproved', 'requestRefused',
                    'approvalReminder', 'deadline'
                )),
    entity_kind text NOT NULL DEFAULT '',
    entity_id   bigint NOT NULL DEFAULT 0,
    approval_id bigint REFERENCES approvals ON DELETE CASCADE,
    link        text NOT NULL DEFAULT '',
    due_at      date,
    read_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (delivery_id, user_id)
);
CREATE INDEX notifications_user ON notifications (user_id, id DESC);
CREATE INDEX notifications_unread ON notifications (user_id) WHERE read_at IS NULL;
CREATE INDEX notifications_approval ON notifications (approval_id) WHERE approval_id IS NOT NULL;

-- Per-recipient delivery record with a random Message-ID persisted before SMTP send
-- so retries after a crash reuse the exact same mail.Message.ID and backup restores
-- never collide with earlier emails.
CREATE TABLE notification_sent (
    delivery_id bigint NOT NULL REFERENCES notification_deliveries ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    message_id  text NOT NULL,
    sent_at     timestamptz,
    refused     boolean NOT NULL DEFAULT false,
    PRIMARY KEY (delivery_id, user_id)
);
CREATE INDEX notification_sent_message ON notification_sent (message_id);

-- Enqueue approvalWaiting deliveries for requests already waiting when upgrading.
INSERT INTO notification_deliveries (
    kind, entity_kind, entity_id, approval_id, approval_step, link, message_token
)
SELECT
    'approvalWaiting',
    a.kind,
    coalesce(r.id, a.id),
    a.id,
    a.step,
    '/approvals',
    md5(random()::text || clock_timestamp()::text || a.id::text)
FROM approvals a
LEFT JOIN time_off_requests r ON r.approval_id = a.id
WHERE a.state = 'pending';
