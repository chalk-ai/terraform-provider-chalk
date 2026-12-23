package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"
	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/chalk-ai/chalk-go/testserver"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func hmsHdfsConfig(serverURL, iceberg string) string {
	return providerConfig(serverURL) + `
resource "chalk_offline_store_connection" "test" {
  environment_id = "test-environment-id"
  name           = "test-hms"
  iceberg = {
` + iceberg + `
  }
}
`
}

// TestOfflineStoreConnectionHmsHdfs covers create, import, and adding then removing Kerberos in place.
func TestOfflineStoreConnectionHmsHdfs(t *testing.T) {
	t.Parallel()
	const name = "chalk_offline_store_connection.test"
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })

	var current *serverv1.OfflineStoreConnection
	store := func(input *serverv1.OfflineStoreConnectionInput) *serverv1.OfflineStoreConnection {
		current = &serverv1.OfflineStoreConnection{
			Id: "test-hms-id", EnvironmentId: "test-environment-id", Name: input.Name,
			Config: &serverv1.OfflineStoreConnectionConfigStored{
				Config: &serverv1.OfflineStoreConnectionConfigStored_Iceberg{Iceberg: input.Config.GetIceberg()},
			},
		}
		return current
	}
	server.OnCreateOfflineStoreConnection().WithBehavior(func(req proto.Message) (proto.Message, error) {
		return &serverv1.CreateOfflineStoreConnectionResponse{
			Connection: store(req.(*serverv1.CreateOfflineStoreConnectionRequest).Connection),
		}, nil
	})
	server.OnUpdateOfflineStoreConnection().WithBehavior(func(req proto.Message) (proto.Message, error) {
		return &serverv1.UpdateOfflineStoreConnectionResponse{
			Connection: store(req.(*serverv1.UpdateOfflineStoreConnectionRequest).Connection),
		}, nil
	})
	server.OnGetOfflineStoreConnection().WithBehavior(func(proto.Message) (proto.Message, error) {
		if current == nil {
			return nil, connect.NewError(connect.CodeNotFound, nil)
		}
		return &serverv1.GetOfflineStoreConnectionResponse{Connection: current}, nil
	})
	server.OnDeleteOfflineStoreConnection().Return(&serverv1.DeleteOfflineStoreConnectionResponse{})

	const base = `
    hms_hdfs = {
      hms_uri       = "metastore.example.com:9083"
      warehouse_uri = "hdfs://nameservice1/warehouse/chalk"
      namespace     = "chalk_dev"
    }`
	const kerberos = `
    hms_hdfs = {
      hms_uri                    = "metastore.example.com:9083"
      warehouse_uri              = "hdfs://nameservice1/warehouse/chalk"
      namespace                  = "chalk_dev"
      kerberos_service_principal = "hive/_HOST@EXAMPLE.COM"
    }`
	inPlace := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
	}}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hmsHdfsConfig(server.URL, base),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "iceberg.hms_hdfs.hms_uri", "metastore.example.com:9083"),
					resource.TestCheckNoResourceAttr(name, "iceberg.hms_hdfs.kerberos_service_principal"),
					func(*terraform.State) error {
						captured := server.GetCapturedRequests("CreateOfflineStoreConnection")
						require.Len(t, captured, 1)
						got := captured[0].(*serverv1.CreateOfflineStoreConnectionRequest).Connection.Config.GetIceberg().GetHmsHdfs()
						require.NotNil(t, got)
						assert.Equal(t, "metastore.example.com:9083", got.HmsUri)
						assert.Equal(t, "hdfs://nameservice1/warehouse/chalk", got.WarehouseUri)
						assert.Equal(t, "chalk_dev", got.Namespace)
						assert.Nil(t, got.KerberosServicePrincipal)
						return nil
					},
				),
			},
			{
				Config:           hmsHdfsConfig(server.URL, kerberos),
				ConfigPlanChecks: inPlace,
				Check:            resource.TestCheckResourceAttr(name, "iceberg.hms_hdfs.kerberos_service_principal", "hive/_HOST@EXAMPLE.COM"),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateId:     "test-environment-id/test-hms-id",
				ImportStateVerify: true,
			},
			{
				Config:           hmsHdfsConfig(server.URL, base),
				ConfigPlanChecks: inPlace,
				Check: func(*terraform.State) error {
					assert.Nil(t, current.Config.GetIceberg().GetHmsHdfs().KerberosServicePrincipal)
					return nil
				},
			},
		},
	})
}

func TestOfflineStoreConnectionIcebergRequiresOneCatalog(t *testing.T) {
	t.Parallel()
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })

	for name, iceberg := range map[string]string{
		"none": "",
		"both": `
    glue_s3 = {
      s3_bucket          = "bucket"
      glue_database_name = "database"
    }
    hms_hdfs = {
      hms_uri       = "metastore.example.com:9083"
      warehouse_uri = "hdfs://nameservice1/warehouse/chalk"
      namespace     = "chalk_dev"
    }`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
				Steps: []resource.TestStep{{
					Config:      hmsHdfsConfig(server.URL, iceberg),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile("Invalid Attribute Combination"),
				}},
			})
		})
	}
}

func TestOfflineStoreConnectionHmsHdfsFormats(t *testing.T) {
	t.Parallel()
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })

	valid := map[string]string{
		"hms_uri":                    "metastore.example.com:9083",
		"warehouse_uri":              "hdfs://nameservice1/warehouse/chalk",
		"namespace":                  "chalk_dev",
		"kerberos_service_principal": "hive/_HOST@EXAMPLE.COM",
	}
	for _, tc := range []struct{ name, attribute, value, err string }{
		{"thrift scheme", "hms_uri", "thrift://metastore.example.com:9083", "must be host:port"},
		{"no port", "hms_uri", "metastore.example.com", "must be host:port"},
		{"not hdfs", "warehouse_uri", "s3://bucket/warehouse", "must be an absolute URI"},
		{"no path", "warehouse_uri", "hdfs://nameservice1", "must be an absolute URI"},
		{"dotted namespace", "namespace", "chalk.dev", "must contain only letters"},
		{"short principal", "kerberos_service_principal", "hive@EXAMPLE.COM", "service/hostname@REALM"},
		{"empty principal", "kerberos_service_principal", "", "service/hostname@REALM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var iceberg strings.Builder
			iceberg.WriteString("    hms_hdfs = {\n")
			for attribute, value := range valid {
				if attribute == tc.attribute {
					value = tc.value
				}
				iceberg.WriteString(fmt.Sprintf("      %s = %q\n", attribute, value))
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
				Steps: []resource.TestStep{{
					Config:      hmsHdfsConfig(server.URL, iceberg.String()+"    }"),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}
