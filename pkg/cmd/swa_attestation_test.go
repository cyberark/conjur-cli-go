package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAttestationTypeNames(t *testing.T) {
	names := attestationTypeNames()

	assert.ElementsMatch(t, []string{"aws_iid", "gcp_service_account", "gemini_enterprise", "k8s_psat", "x509pop"}, names)
}

func TestNewAttestationConfiguration(t *testing.T) {
	cfg, err := newAttestationConfiguration("aws_iid")

	assert.NoError(t, err)
	assert.NotNil(t, cfg.AwsIid)
	assert.Nil(t, cfg.GcpServiceAccount)
}

func TestNewAttestationConfiguration_Invalid(t *testing.T) {
	_, err := newAttestationConfiguration("bogus")

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "aws_iid")
}

func TestFillAttestationRequiredFields(t *testing.T) {
	t.Run("aws_iid needs nothing, no-op", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		cfg, err := newAttestationConfiguration("aws_iid")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "aws_iid", cfg)

		assert.NoError(t, err)
	})

	t.Run("k8s_psat needs nothing, no-op", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		cfg, err := newAttestationConfiguration("k8s_psat")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "k8s_psat", cfg)

		assert.NoError(t, err)
	})

	t.Run("gcp_service_account missing --allowed-project-ids, non-interactive, fails clearly", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		cfg, err := newAttestationConfiguration("gcp_service_account")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "gcp_service_account", cfg)

		assert.ErrorContains(t, err, "--allowed-project-ids")
	})

	t.Run("gcp_service_account with --allowed-project-ids populates the sub-object", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		assert.NoError(t, cmd.Flags().Set("allowed-project-ids", "proj1,proj2"))
		cfg, err := newAttestationConfiguration("gcp_service_account")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "gcp_service_account", cfg)

		assert.NoError(t, err)
		assert.Equal(t, []string{"proj1", "proj2"}, cfg.GcpServiceAccount.AllowedProjectIds)
	})

	t.Run("gcp_service_account, interactive with TTY, prompts for --allowed-project-ids", func(t *testing.T) {
		withPromptingSeams(t, true, "proj1,proj2")
		cmd := newTestCmdWithOutputContext(true)
		addAttestationRequiredFlags(cmd)
		cfg, err := newAttestationConfiguration("gcp_service_account")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "gcp_service_account", cfg)

		assert.NoError(t, err)
		assert.Equal(t, []string{"proj1", "proj2"}, cfg.GcpServiceAccount.AllowedProjectIds)
	})

	t.Run("gemini_enterprise missing --allowed-org-ids, non-interactive, fails clearly", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		cfg, err := newAttestationConfiguration("gemini_enterprise")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "gemini_enterprise", cfg)

		assert.ErrorContains(t, err, "--allowed-org-ids")
	})

	t.Run("gemini_enterprise with --allowed-org-ids populates the sub-object", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		assert.NoError(t, cmd.Flags().Set("allowed-org-ids", "org1"))
		cfg, err := newAttestationConfiguration("gemini_enterprise")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "gemini_enterprise", cfg)

		assert.NoError(t, err)
		assert.Equal(t, []string{"org1"}, cfg.GeminiEnterprise.AllowedOrgIds)
	})

	t.Run("x509pop missing --ca-certificate-file, non-interactive, fails clearly", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		cfg, err := newAttestationConfiguration("x509pop")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "x509pop", cfg)

		assert.ErrorContains(t, err, "--ca-certificate-file")
	})

	t.Run("x509pop with --ca-certificate-file reads the file's contents", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ca.pem")
		assert.NoError(t, os.WriteFile(path, []byte("PEMDATA"), 0o600))
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		assert.NoError(t, cmd.Flags().Set("ca-certificate-file", path))
		cfg, err := newAttestationConfiguration("x509pop")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "x509pop", cfg)

		assert.NoError(t, err)
		assert.Equal(t, "PEMDATA", cfg.X509pop.CaCertificates)
	})

	t.Run("x509pop, interactive with TTY, prompts for --ca-certificate-file path", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ca.pem")
		assert.NoError(t, os.WriteFile(path, []byte("PEMDATA"), 0o600))
		withPromptingSeams(t, true, path)
		cmd := newTestCmdWithOutputContext(true)
		addAttestationRequiredFlags(cmd)
		cfg, err := newAttestationConfiguration("x509pop")
		assert.NoError(t, err)

		err = fillAttestationRequiredFields(cmd, "x509pop", cfg)

		assert.NoError(t, err)
		assert.Equal(t, "PEMDATA", cfg.X509pop.CaCertificates)
	})
}

func TestCheckAttestationFlagMismatch(t *testing.T) {
	t.Run("no companion flags, no attestation type, no error", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)

		err := checkAttestationFlagMismatch(cmd, "")

		assert.NoError(t, err)
	})

	t.Run("companion flag without --attestation errors", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		assert.NoError(t, cmd.Flags().Set("allowed-project-ids", "proj1"))

		err := checkAttestationFlagMismatch(cmd, "")

		assert.ErrorContains(t, err, "flag --allowed-project-ids requires --attestation")
	})

	t.Run("companion flag for a different attestation type errors", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		assert.NoError(t, cmd.Flags().Set("allowed-org-ids", "org1"))

		err := checkAttestationFlagMismatch(cmd, "gcp_service_account")

		assert.ErrorContains(t, err, `flag --allowed-org-ids is not used by attestation type "gcp_service_account"`)
	})

	t.Run("companion flag set alongside a no-requirement type errors", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		assert.NoError(t, cmd.Flags().Set("ca-certificate-file", "/tmp/ca.pem"))

		err := checkAttestationFlagMismatch(cmd, "aws_iid")

		assert.ErrorContains(t, err, `flag --ca-certificate-file is not used by attestation type "aws_iid"`)
	})

	t.Run("companion flag matching its own attestation type is fine", func(t *testing.T) {
		cmd := newTestCmdWithOutputContext(false)
		addAttestationRequiredFlags(cmd)
		assert.NoError(t, cmd.Flags().Set("allowed-project-ids", "proj1"))

		err := checkAttestationFlagMismatch(cmd, "gcp_service_account")

		assert.NoError(t, err)
	})
}
