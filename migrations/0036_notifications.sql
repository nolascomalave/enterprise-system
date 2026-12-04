-- ============================================================================
-- 0036_notifications.sql
-- Notificaciones in-app por usuario/tenant y outbox transaccional.
--
-- user_id NULL representa una notificación dirigida a todo el tenant (por
-- ejemplo, eventos de relación holding/subsidiary). El estado de lectura sigue
-- siendo por usuario en notification_reads.
-- ============================================================================

CREATE TABLE IF NOT EXISTS tenants.notifications (
  id             uuid        PRIMARY KEY DEFAULT uuidv7(),
  tenant_id      uuid        NOT NULL REFERENCES global.subscriptions (id) ON DELETE RESTRICT,
  user_id        uuid,
  type           text        NOT NULL,
  title          text        NOT NULL,
  body           text        NOT NULL DEFAULT '',
  resource_type  text,
  resource_id    uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),

  CONSTRAINT notifications_type_chk CHECK (btrim(type) <> ''),
  CONSTRAINT notifications_title_chk CHECK (btrim(title) <> ''),
  CONSTRAINT notifications_id_tenant_uq UNIQUE (id, tenant_id)
);

CREATE INDEX IF NOT EXISTS idx_notifications_tenant_user_created
  ON tenants.notifications (tenant_id, user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_notifications_tenant_created
  ON tenants.notifications (tenant_id, created_at DESC);

ALTER TABLE tenants.notifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants.notifications FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS notifications_isolation ON tenants.notifications;
CREATE POLICY notifications_isolation
  ON tenants.notifications
  FOR ALL
  USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

DROP TRIGGER IF EXISTS notifications_audit_trg ON tenants.notifications;
CREATE TRIGGER notifications_audit_trg
  AFTER INSERT OR UPDATE OR DELETE ON tenants.notifications
  FOR EACH ROW EXECUTE FUNCTION audit.fn_log_change();

COMMENT ON TABLE tenants.notifications IS
  'Notificaciones in-app; user_id NULL significa tenant-wide.';
COMMENT ON COLUMN tenants.notifications.user_id IS
  'Party ID destinatario; NULL para todos los usuarios del tenant.';

-- ----------------------------------------------------------------------------
-- Estado de lectura por usuario
-- ----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS tenants.notification_reads (
  notification_id uuid        NOT NULL,
  user_id         uuid        NOT NULL,
  tenant_id       uuid        NOT NULL REFERENCES global.subscriptions (id) ON DELETE RESTRICT,
  read_at         timestamptz NOT NULL DEFAULT now(),

  PRIMARY KEY (notification_id, user_id),
  CONSTRAINT notification_reads_notification_fk
    FOREIGN KEY (notification_id, tenant_id)
    REFERENCES tenants.notifications (id, tenant_id)
    ON UPDATE RESTRICT ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_notification_reads_tenant_user
  ON tenants.notification_reads (tenant_id, user_id);

ALTER TABLE tenants.notification_reads ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants.notification_reads FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS notification_reads_isolation ON tenants.notification_reads;
CREATE POLICY notification_reads_isolation
  ON tenants.notification_reads
  FOR ALL
  USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

DROP TRIGGER IF EXISTS notification_reads_audit_trg ON tenants.notification_reads;
CREATE TRIGGER notification_reads_audit_trg
  AFTER INSERT OR UPDATE OR DELETE ON tenants.notification_reads
  FOR EACH ROW EXECUTE FUNCTION audit.fn_log_change();

-- ----------------------------------------------------------------------------
-- Outbox transaccional
-- ----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS tenants.notification_outbox (
  id           uuid        PRIMARY KEY DEFAULT uuidv7(),
  tenant_id    uuid        NOT NULL REFERENCES global.subscriptions (id) ON DELETE RESTRICT,
  event_type   text        NOT NULL,
  payload      jsonb       NOT NULL DEFAULT '{}'::jsonb,
  processed_at timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now(),

  CONSTRAINT notification_outbox_event_type_chk CHECK (btrim(event_type) <> ''),
  CONSTRAINT notification_outbox_payload_chk CHECK (jsonb_typeof(payload) = 'object')
);

CREATE INDEX IF NOT EXISTS idx_notification_outbox_pending
  ON tenants.notification_outbox (tenant_id, created_at)
  WHERE processed_at IS NULL;

ALTER TABLE tenants.notification_outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants.notification_outbox FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS notification_outbox_isolation ON tenants.notification_outbox;
CREATE POLICY notification_outbox_isolation
  ON tenants.notification_outbox
  FOR ALL
  USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

DROP TRIGGER IF EXISTS notification_outbox_audit_trg ON tenants.notification_outbox;
CREATE TRIGGER notification_outbox_audit_trg
  AFTER INSERT OR UPDATE OR DELETE ON tenants.notification_outbox
  FOR EACH ROW EXECUTE FUNCTION audit.fn_log_change();
