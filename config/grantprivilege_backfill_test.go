package config

import (
	"context"
	"errors"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
	xpresource "github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource/fake"
	"github.com/crossplane/upjet/v2/pkg/controller"
	"github.com/crossplane/upjet/v2/pkg/terraform"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lansweeper-oss/provider-clickhousedbops/apis/namespaced/clickhousedbops/v1alpha1"
)

func TestBackfillGrantPrivilegeDefaults(t *testing.T) {
	cases := map[string]struct {
		obs     map[string]any
		getErr  error
		setErr  error
		wantObs map[string]any
		wantErr bool
	}{
		"SeedsBothFieldsWhenMissing": {
			obs: map[string]any{
				"privilege_name": "SELECT",
			},
			wantObs: map[string]any{
				"privilege_name": "SELECT",
				"current_grants": false,
				"grant_option":   false,
			},
		},
		"SeedsOnlyMissingField": {
			obs: map[string]any{
				"grant_option":   true,
				"privilege_name": "SELECT",
			},
			wantObs: map[string]any{
				"grant_option":   true,
				"privilege_name": "SELECT",
				"current_grants": false,
			},
		},
		"NoOpWhenBothPresent": {
			obs: map[string]any{
				"current_grants": true,
				"grant_option":   true,
				"privilege_name": "SELECT",
			},
			wantObs: map[string]any{
				"current_grants": true,
				"grant_option":   true,
				"privilege_name": "SELECT",
			},
		},
		"SkipsWhenNilObservation": {
			obs:     nil,
			wantObs: nil,
		},
		"SkipsWhenEmptyObservation": {
			obs:     map[string]any{},
			wantObs: map[string]any{},
		},
		"SkipsWhenOnlyBackfillFieldsPresent": {
			obs: map[string]any{
				"grant_option": true,
			},
			wantObs: map[string]any{
				"grant_option": true,
			},
		},
		"ReturnsGetObservationError": {
			getErr:  errors.New("storage error"),
			wantErr: true,
		},
		"ReturnsSetObservationError": {
			obs: map[string]any{
				"privilege_name": "SELECT",
			},
			setErr:  errors.New("write error"),
			wantErr: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mg := &fakeManaged{
				Managed: &fake.Managed{},
				obs:     tc.obs,
				getErr:  tc.getErr,
				setErr:  tc.setErr,
			}

			init := backfillGrantPrivilegeDefaults()(nil)
			err := init.Initialize(context.Background(), mg)

			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantObs, mg.obs)
		})
	}
}

// TestGrantPrivilegeRebuiltStateCurrentGrants checks the state that upjet rebuilds for a grant
// with an empty status.atProvider. A null current_grants there leaves the grant stuck,
// because the plan to its default requires a replacement.
func TestGrantPrivilegeRebuiltStateCurrentGrants(t *testing.T) {
	cases := map[string]struct {
		currentGrants *bool
		want          bool
	}{
		"DefaultsToFalseWhenUnset": {currentGrants: nil, want: false},
		"KeepsFalse":               {currentGrants: new(false), want: false},
		"KeepsTrue":                {currentGrants: new(true), want: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mg := &v1alpha1.GrantPrivilege{}
			mg.SetUID("test")
			mg.Spec.ForProvider = v1alpha1.GrantPrivilegeParameters{
				PrivilegeName:   new("SELECT"),
				DatabaseName:    new("testdb"),
				GranteeRoleName: new("testrole"),
				CurrentGrants:   tc.currentGrants,
			}

			setup := func(context.Context, client.Client, xpresource.Managed) (terraform.Setup, error) {
				return terraform.Setup{}, nil
			}
			store := controller.NewOperationStore(logging.NewNopLogger())
			connector := controller.NewTerraformPluginFrameworkConnector(nil, setup,
				GetProviderNamespaced().Resources["clickhousedbops_grant_privilege"], store,
				controller.WithTerraformPluginFrameworkManagementPolicies(true))

			_, _, sch, _, err := connector.ReconstructFrameworkTerraformState(ctx, mg, logging.NewNopLogger())
			require.NoError(t, err)

			state, err := store.Tracker(mg).GetFrameworkTFState().Unmarshal(sch.Type().TerraformType(ctx))
			require.NoError(t, err)
			attrs := map[string]tftypes.Value{}
			require.NoError(t, state.As(&attrs))

			var got *bool
			require.NoError(t, attrs["current_grants"].As(&got))
			require.NotNil(t, got, "current_grants must not be null")
			assert.Equal(t, tc.want, *got)
		})
	}
}
