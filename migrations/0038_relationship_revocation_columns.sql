-- ============================================================================
-- 0038_relationship_revocation_columns.sql
-- Separa cancelación (PENDING) de revocación (APPROVED) y fija issued_at en
-- las invitaciones.
-- ============================================================================

ALTER TABLE global.tenant_relationships
  ADD COLUMN IF NOT EXISTS revoked_at timestamptz,
  ADD COLUMN IF NOT EXISTS revocation_reason text;

-- The cycle-check projection mirrors relationship status. It must accept
-- REVOKED so the trigger does not fail when an APPROVED edge is revoked.
ALTER TABLE global.tenant_relationship_edges
  DROP CONSTRAINT IF EXISTS tenant_relationship_edges_status_chk;
ALTER TABLE global.tenant_relationship_edges
  ADD CONSTRAINT tenant_relationship_edges_status_chk
  CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'CANCELED', 'REVOKED'));

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
     WHERE conname = 'tenant_relationships_status_chk'
       AND conrelid = 'global.tenant_relationships'::regclass
  ) THEN
    ALTER TABLE global.tenant_relationships
      ADD CONSTRAINT tenant_relationships_status_chk
      CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'CANCELED', 'REVOKED'));
  ELSE
    ALTER TABLE global.tenant_relationships
      DROP CONSTRAINT tenant_relationships_status_chk;
    ALTER TABLE global.tenant_relationships
      ADD CONSTRAINT tenant_relationships_status_chk
      CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'CANCELED', 'REVOKED'));
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
     WHERE conname = 'tenant_relationships_revoked_at_chk'
       AND conrelid = 'global.tenant_relationships'::regclass
  ) THEN
    ALTER TABLE global.tenant_relationships
      ADD CONSTRAINT tenant_relationships_revoked_at_chk
      CHECK (
        (status = 'REVOKED' AND revoked_at IS NOT NULL)
        OR (status <> 'REVOKED' AND revoked_at IS NULL)
      );
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
     WHERE conname = 'tenant_relationships_revocation_reason_chk'
       AND conrelid = 'global.tenant_relationships'::regclass
  ) THEN
    ALTER TABLE global.tenant_relationships
      ADD CONSTRAINT tenant_relationships_revocation_reason_chk
      CHECK (revocation_reason IS NULL OR revoked_at IS NOT NULL);
  END IF;
END
$$;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM information_schema.columns
     WHERE table_schema = 'global'
       AND table_name = 'tenant_relationship_invites'
       AND column_name = 'issued_at'
  ) THEN
    ALTER TABLE global.tenant_relationship_invites
      ADD COLUMN issued_at timestamptz NOT NULL DEFAULT now();
    -- Preserve the historical emission date for rows created before 0038.
    UPDATE global.tenant_relationship_invites
       SET issued_at = created_at;
  END IF;
END
$$;

COMMENT ON COLUMN global.tenant_relationships.revoked_at IS
  'Fecha de revocación de una relación APPROVED; NULL en CANCELED/REJECTED.';
COMMENT ON COLUMN global.tenant_relationships.revocation_reason IS
  'Motivo de revocación; solo puede existir si revoked_at no es NULL.';
COMMENT ON COLUMN global.tenant_relationship_invites.issued_at IS
  'Fecha de emisión del token; no depende de created_at.';
