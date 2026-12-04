-- ============================================================================
-- 0037_audit_notification_reads_record_id.sql
-- Permite auditar notification_reads, que no tiene columna id ni party_id.
-- El record_id usa notification_id como identificador estable.
-- ============================================================================

CREATE OR REPLACE FUNCTION audit.fn_log_change()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, audit
AS $$
DECLARE
  v_old        jsonb;
  v_new        jsonb;
  v_changed    jsonb := '{}'::jsonb;
  v_operation  text;
  v_changed_by uuid;
  v_tenant_id  uuid;
  v_session_id uuid;
  v_record_id  text;
  v_key        text;
BEGIN
  v_changed_by := NULLIF(current_setting('app.current_user_id', true), '')::uuid;
  v_tenant_id  := NULLIF(current_setting('app.current_tenant_id', true), '')::uuid;
  v_session_id := NULLIF(current_setting('app.current_session_id', true), '')::uuid;

  IF TG_OP = 'INSERT' THEN
    v_new        := to_jsonb(NEW);
    v_operation  := 'INSERT';
    v_changed    := v_new;
  ELSIF TG_OP = 'DELETE' THEN
    v_old        := to_jsonb(OLD);
    v_operation  := 'DELETE';
    v_changed    := v_old;
  ELSE
    v_old := to_jsonb(OLD);
    v_new := to_jsonb(NEW);

    IF (v_old->>'deleted_at') IS NULL AND (v_new->>'deleted_at') IS NOT NULL THEN
      v_operation := 'SOFT_DELETE';
    ELSE
      v_operation := 'UPDATE';
    END IF;

    SELECT COALESCE(jsonb_object_agg(COALESCE(n.key, o.key), n.value), '{}'::jsonb)
      INTO v_changed
      FROM jsonb_each(v_new) AS n
      FULL OUTER JOIN jsonb_each(v_old) AS o ON o.key = n.key
     WHERE n.value IS DISTINCT FROM o.value;
  END IF;

  -- La mayoría de las tablas usan `id`; employees usa `party_id` y
  -- notification_reads usa `notification_id` como clave compuesta.
  v_record_id := COALESCE(
    (COALESCE(v_new, v_old))->>'id',
    (COALESCE(v_new, v_old))->>'party_id',
    (COALESCE(v_new, v_old))->>'notification_id'
  );

  IF TG_NARGS > 0 THEN
    FOREACH v_key IN ARRAY TG_ARGV LOOP
      IF v_old IS NOT NULL THEN
        v_old := v_old - v_key;
      END IF;
      IF v_new IS NOT NULL THEN
        v_new := v_new - v_key;
      END IF;
      v_changed := v_changed - v_key;
    END LOOP;
  END IF;

  IF v_tenant_id IS NULL THEN
    v_tenant_id := (COALESCE(v_new, v_old)->>'tenant_id')::uuid;
  END IF;

  INSERT INTO audit.change_log (
    table_name,
    record_id,
    operation,
    old_data,
    new_data,
    changed_fields,
    changed_by,
    tenant_id,
    session_id
  ) VALUES (
    TG_TABLE_SCHEMA || '.' || TG_TABLE_NAME,
    v_record_id,
    v_operation,
    v_old,
    v_new,
    v_changed,
    v_changed_by,
    v_tenant_id,
    v_session_id
  );

  RETURN NULL;
END;
$$;

COMMENT ON FUNCTION audit.fn_log_change() IS
  'Registra INSERT/UPDATE/SOFT_DELETE/DELETE en audit.change_log y calcula changed_fields.';
