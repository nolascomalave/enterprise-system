-- ============================================================================
-- 0039_user_app_preferences_platform_app.sql
-- Permite que una app FIRST_PARTY/PLATFORM (tenant_id NULL) guarde
-- preferencias para cualquier tenant, manteniendo el rechazo de apps
-- tenant-specific de otro tenant.
-- ============================================================================

ALTER TABLE tenants.user_app_preferences
  DROP CONSTRAINT IF EXISTS user_app_preferences_app_fk;

-- La app es global; el tenant de la app se valida en el trigger para aceptar
-- PLATFORM (tenant_id NULL) sin relajar el aislamiento entre tenants.
ALTER TABLE tenants.user_app_preferences
  ADD CONSTRAINT user_app_preferences_app_fk
    FOREIGN KEY (client_application_id)
    REFERENCES global.client_applications (id)
    ON UPDATE RESTRICT ON DELETE RESTRICT;

CREATE OR REPLACE FUNCTION tenants.fn_user_app_preferences_validate_app()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog
AS $$
BEGIN
  IF NOT EXISTS (
    SELECT 1
      FROM global.client_applications ca
     WHERE ca.id = NEW.client_application_id
       AND ca.deleted_at IS NULL
       AND (ca.tenant_id IS NULL OR ca.tenant_id = NEW.tenant_id)
  ) THEN
    RAISE EXCEPTION 'client application % is not allowed for tenant %',
      NEW.client_application_id, NEW.tenant_id
      USING ERRCODE = 'foreign_key_violation';
  END IF;
  RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS user_app_preferences_app_tenant_trg
  ON tenants.user_app_preferences;

CREATE TRIGGER user_app_preferences_app_tenant_trg
  BEFORE INSERT OR UPDATE ON tenants.user_app_preferences
  FOR EACH ROW EXECUTE FUNCTION tenants.fn_user_app_preferences_validate_app();

COMMENT ON FUNCTION tenants.fn_user_app_preferences_validate_app() IS
  'Valida que la app de preferencias sea PLATFORM (tenant NULL) o pertenezca al tenant de la fila.';
