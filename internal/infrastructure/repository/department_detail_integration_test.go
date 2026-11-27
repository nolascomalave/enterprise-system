package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"enterprise-system/internal/domain"
	"enterprise-system/internal/infrastructure/enttenant"
	"enterprise-system/internal/infrastructure/repository"
	"enterprise-system/internal/infrastructure/transaction"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errDepartmentDetailRollback = errors.New("rollback department detail test transaction")

func TestOrgStructureRepositoryDepartmentDetailAndGroups(t *testing.T) {
	client, manager := openRepositoryIntegrationClient(t)
	tenantID := uuid.New()
	ctx := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: tenantID})
	repo := repository.NewOrgStructureRepository(client)
	now := time.Now().UTC().Truncate(time.Second)

	departmentID, deletedDepartmentID := uuid.New(), uuid.New()
	groupA, groupB, deletedGroup := uuid.New(), uuid.New(), uuid.New()

	err := manager.WithinTransaction(ctx, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)

		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Department Tenant', $2, 'ACTIVE')`,
			tenantID, "department-"+tenantID.String())
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.departments
				(id, tenant_id, name, code, unit_type, created_at, updated_at, deleted_at)
			VALUES
				($1, $2, 'Platform', 'PLAT', 'DEPARTMENT', $3, $3, NULL),
				($4, $2, 'Deleted', 'DEL', 'DEPARTMENT', $3, $3, now())`,
			departmentID, tenantID, now, deletedDepartmentID)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.corporate_groups
				(id, tenant_id, name, description, created_at, updated_at, deleted_at)
			VALUES
				($1, $2, 'Holding Norte', 'Norte', $3, $3, NULL),
				($4, $2, 'Holding Sur', 'Sur', $3, $3, NULL),
				($5, $2, 'Holding Deleted', 'Deleted', $3, $3, now())`,
			groupA, tenantID, now, groupB, deletedGroup)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.department_group_assignments
				(tenant_id, department_id, corporate_group_id)
			VALUES ($1, $2, $3), ($1, $2, $4), ($1, $2, $5)`,
			tenantID, departmentID, groupA, groupB, deletedGroup)
		require.NoError(t, err)

		department, err := repo.GetDepartmentByID(ctx, tenantID, departmentID)
		require.NoError(t, err)
		require.NotNil(t, department)
		assert.Equal(t, "Platform", department.Name)

		_, err = repo.GetDepartmentByID(ctx, tenantID, deletedDepartmentID)
		require.ErrorIs(t, err, domain.ErrDepartmentNotFound)
		_, err = repo.GetDepartmentByID(ctx, uuid.New(), departmentID)
		require.ErrorIs(t, err, domain.ErrDepartmentNotFound)

		groups, err := repo.GetDepartmentGroups(ctx, tenantID, departmentID)
		require.NoError(t, err)
		require.Len(t, groups, 2, "soft-deleted groups must be excluded")
		assert.Equal(t, "Holding Norte", groups[0].Name)
		assert.Equal(t, "Holding Sur", groups[1].Name)

		return errDepartmentDetailRollback
	})
	require.ErrorIs(t, err, errDepartmentDetailRollback)
}
