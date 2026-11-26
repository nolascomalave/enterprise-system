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

var errEmployeeByIDRollback = errors.New("rollback employee lookup test transaction")

func TestOrgStructureRepositoryGetEmployeeByID(t *testing.T) {
	client, manager := openRepositoryIntegrationClient(t)
	tenantID := uuid.New()
	ctx := enttenant.WithSessionContext(context.Background(), enttenant.SessionContext{TenantID: tenantID})
	repo := repository.NewOrgStructureRepository(client)
	now := time.Now().UTC().Truncate(time.Second)

	employeeParty, deletedParty := uuid.New(), uuid.New()
	jobFamilyID, jobID, departmentID := uuid.New(), uuid.New(), uuid.New()

	err := manager.WithinTransaction(ctx, func(ctx context.Context) error {
		tx, ok := transaction.TxFromContext(ctx)
		require.True(t, ok)

		_, err := tx.ExecContext(ctx, `
			INSERT INTO global.subscriptions (id, name, slug, status)
			VALUES ($1, 'Employee Tenant', $2, 'ACTIVE')`,
			tenantID, "employee-"+tenantID.String())
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.parties (id, tenant_id, party_type, display_name, record_status)
			VALUES ($1, $2, 'INDIVIDUAL', 'Employee One', 'ACTIVE'),
			       ($3, $2, 'INDIVIDUAL', 'Employee Deleted', 'ACTIVE')`,
			employeeParty, tenantID, deletedParty)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.job_families (id, tenant_id, name, code)
			VALUES ($1, $2, 'Engineering', 'ENG')`, jobFamilyID, tenantID)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.jobs (id, tenant_id, job_family_id, title, code)
			VALUES ($1, $2, $3, 'Engineer', 'ENG-1')`, jobID, tenantID, jobFamilyID)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.departments (id, tenant_id, name, code, unit_type)
			VALUES ($1, $2, 'Platform', 'PLAT', 'DEPARTMENT')`, departmentID, tenantID)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO tenants.employees
				(party_id, tenant_id, employee_code, hire_date, status, job_id, department_id, deleted_at)
			VALUES
				($1, $2, 'EMP-1', $3, 'ACTIVE', $4, $5, NULL),
				($6, $2, 'EMP-2', $3, 'ACTIVE', $4, $5, now())`,
			employeeParty, tenantID, now, jobID, departmentID, deletedParty)
		require.NoError(t, err)

		employee, err := repo.GetEmployeeByID(ctx, tenantID, employeeParty)
		require.NoError(t, err)
		require.NotNil(t, employee)
		assert.Equal(t, employeeParty, employee.PartyID)
		assert.Equal(t, "EMP-1", employee.EmployeeCode)

		_, err = repo.GetEmployeeByID(ctx, tenantID, deletedParty)
		require.ErrorIs(t, err, domain.ErrEmployeeNotFound)

		_, err = repo.GetEmployeeByID(ctx, uuid.New(), employeeParty)
		require.ErrorIs(t, err, domain.ErrEmployeeNotFound)

		return errEmployeeByIDRollback
	})
	require.ErrorIs(t, err, errEmployeeByIDRollback)
}
