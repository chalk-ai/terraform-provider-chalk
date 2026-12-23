package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testBGPResource = "chalk_unmanaged_cluster_background_persistence.test"

func bgpKerberosConfig(serverURL, kafkaExtra, topLevelExtra string) string {
	return providerConfig(serverURL) + fmt.Sprintf(`
resource "chalk_unmanaged_cluster_background_persistence" "test" {
  kube_cluster_id      = "test-kube-cluster"
  service_account_name = "test-sa"
  namespace            = "default"
  writers = [{
    bus_subscriber_type   = "GO_METRICS_BUS_WRITER"
    default_replica_count = 1
  }]
  kafka = {
    bootstrap_servers    = "kafka:9093"
    dlq_topic            = "dlq"
    metrics_bus_topic_id = "metrics-bus"
    result_bus_topic_id  = "result-bus"
%s
  }
%s
}
`, kafkaExtra, topLevelExtra)
}

const testBGPKafkaKerberosHCL = `
    security_protocol     = "SASL_SSL"
    sasl_mechanism        = "GSSAPI"
    kerberos_principal    = "chalk@EXAMPLE.COM"
    kerberos_service_name = "kafka"
`

// TestUnmanagedClusterBGPKerberos covers a Kerberos-only Kafka setup without a SASL secret or offline
// store topics: create, an empty follow-up plan, import, update and removal.
func TestUnmanagedClusterBGPKerberos(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerBGP(t)
	specs := func() *serverv1.BackgroundPersistenceDeploymentSpecs {
		captured := server.GetCapturedRequests("CreateClusterBackgroundPersistence")
		require.NotEmpty(t, captured)
		return captured[len(captured)-1].(*serverv1.CreateClusterBackgroundPersistenceRequest).Specs
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: bgpKerberosConfig(server.URL, testBGPKafkaKerberosHCL, `
  kerberos = {
    keytab_secret_name = "keytab-secret"
    conf_secret_name   = "krb5-secret"
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testBGPResource, "kafka.kerberos_principal", "chalk@EXAMPLE.COM"),
					resource.TestCheckResourceAttr(testBGPResource, "kerberos.keytab_secret_name", "keytab-secret"),
					resource.TestCheckNoResourceAttr(testBGPResource, "kafka.sasl_secret"),
					resource.TestCheckNoResourceAttr(testBGPResource, "kafka.offline_store_bus_upload_topic_id"),
					func(*terraform.State) error {
						got := specs()
						assert.Equal(t, "GSSAPI", got.KafkaSaslMechanism)
						assert.Equal(t, "chalk@EXAMPLE.COM", got.ChalkKafkaKerberosPrincipal)
						assert.Equal(t, "kafka", got.ChalkKafkaKerberosServiceName)
						assert.Empty(t, got.KafkaSaslSecret)
						assert.Equal(t, "keytab-secret", got.CommonPersistenceSpecs.Kerberos.KeytabSecretName)
						assert.Equal(t, "krb5-secret", got.CommonPersistenceSpecs.Kerberos.ConfSecretName)
						assert.Empty(t, got.CommonPersistenceSpecs.BqUploadTopic)
						assert.Empty(t, got.CommonPersistenceSpecs.BigqueryStreamingWriteTopic)
						return nil
					},
				),
			},
			{
				ResourceName:      testBGPResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: bgpKerberosConfig(server.URL, testBGPKafkaKerberosHCL, `
  kerberos = {
    keytab_secret_name   = "keytab-secret"
    realm                = "EXAMPLE.COM"
    kdc_master           = "kdc.example.com"
    kdc_conf_secret_name = "kdc-secret"
    service_principals = [{
      host              = "broker.example.com"
      service_principal = "kafka/broker.example.com@EXAMPLE.COM"
    }]
  }`),
				Check: func(*terraform.State) error {
					got := specs().CommonPersistenceSpecs.Kerberos
					assert.Empty(t, got.ConfSecretName)
					assert.Equal(t, "EXAMPLE.COM", got.Realm)
					assert.Equal(t, "kdc.example.com", got.KdcMaster)
					assert.Equal(t, "kdc-secret", got.KdcConfSecretName)
					require.Len(t, got.ServicePrincipals, 1)
					assert.Equal(t, "broker.example.com", got.ServicePrincipals[0].Host)
					assert.Equal(t, "kafka/broker.example.com@EXAMPLE.COM", got.ServicePrincipals[0].ServicePrincipal)
					return nil
				},
			},
			{
				Config: bgpKerberosConfig(server.URL, `    sasl_secret = "my-secret"`, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(testBGPResource, "kerberos.keytab_secret_name"),
					func(*terraform.State) error {
						assert.Nil(t, specs().CommonPersistenceSpecs.Kerberos)
						assert.Empty(t, specs().ChalkKafkaKerberosPrincipal)
						return nil
					},
				),
			},
		},
	})
}

// TestUnmanagedClusterBGPEmptyOfflineStoreTopics verifies that configurations that set the formerly
// required topics to "" still plan no changes.
func TestUnmanagedClusterBGPEmptyOfflineStoreTopics(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerBGP(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{{
			Config: bgpKerberosConfig(server.URL, `
    sasl_secret                                = "my-secret"
    offline_store_bus_upload_topic_id          = ""
    offline_store_bus_streaming_write_topic_id = ""`, ""),
			Check: resource.TestCheckResourceAttr(testBGPResource, "kafka.offline_store_bus_upload_topic_id", ""),
		}},
	})
}

// TestUnmanagedClusterBGPSwitchToKerberos verifies that switching from a password to Kerberos drops
// the stored SASL secret, whether it was configured or found by the server.
func TestUnmanagedClusterBGPSwitchToKerberos(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerBGP(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: bgpKerberosConfig(server.URL, `    sasl_secret = "old-secret"`, ""),
				Check:  resource.TestCheckResourceAttr(testBGPResource, "kafka.sasl_secret", "old-secret"),
			},
			{
				Config: bgpKerberosConfig(server.URL, testBGPKafkaKerberosHCL, `
  kerberos = {
    keytab_secret_name = "keytab-secret"
    realm              = "EXAMPLE.COM"
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(testBGPResource, "kafka.sasl_secret"),
					func(*terraform.State) error {
						captured := server.GetCapturedRequests("CreateClusterBackgroundPersistence")
						require.NotEmpty(t, captured)
						assert.Empty(t, captured[len(captured)-1].(*serverv1.CreateClusterBackgroundPersistenceRequest).Specs.KafkaSaslSecret)
						return nil
					},
				),
			},
		},
	})
}

func TestUnmanagedClusterBGPKerberosValidation(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerBGP(t)
	kerberos := func(attributes string) string {
		return "  kerberos = {\n    keytab_secret_name = \"keytab-secret\"\n" + attributes + "\n  }"
	}

	for name, tc := range map[string]struct{ kafka, kerberos, err string }{
		"principal without kerberos block": {kafka: testBGPKafkaKerberosHCL, err: "Invalid Attribute Combination"},
		"service name without principal":   {kafka: `kerberos_service_name = "kafka"`, err: "Invalid Attribute Combination"},
		"GSSAPI without principal":         {kafka: `sasl_mechanism = "GSSAPI"`, kerberos: kerberos(""), err: "kafka.kerberos_principal is required"},
		"principal with another mechanism": {
			kafka: "sasl_mechanism = \"SCRAM-SHA-512\"\nkerberos_principal = \"chalk@EXAMPLE.COM\"", kerberos: kerberos(""),
			err: "requires kafka.sasl_mechanism to be",
		},
		"principal without realm": {
			kafka: "sasl_mechanism = \"GSSAPI\"\nkerberos_principal = \"chalk\"", kerberos: kerberos(""),
			err: "must look like name@REALM",
		},
		"conf secret with realm": {
			kerberos: kerberos("conf_secret_name = \"krb5-secret\"\nrealm = \"EXAMPLE.COM\""), err: "Invalid Attribute Combination",
		},
		"kdc without realm":        {kerberos: kerberos(`kdc_master = "kdc.example.com"`), err: "Invalid Attribute Combination"},
		"empty string":             {kerberos: kerberos(`realm = ""`), err: "string length must be at least 1"},
		"empty service principals": {kerberos: kerberos(`service_principals = []`), err: "at least 1 elements"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
				Steps: []resource.TestStep{{
					Config:      bgpKerberosConfig(server.URL, tc.kafka, tc.kerberos),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.err),
				}},
			})
		})
	}
}

// TestUnmanagedClusterBGPKerberosWithoutBootstrapServers verifies that Kerberos Kafka is not read back
// as Google Pub/Sub when the server has neither bootstrap servers nor a SASL secret.
func TestUnmanagedClusterBGPKerberosWithoutBootstrapServers(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerBGP(t)
	config := bgpKerberosConfig(server.URL, testBGPKafkaKerberosHCL, `
  kerberos = {
    keytab_secret_name = "keytab-secret"
    realm              = "EXAMPLE.COM"
  }`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{{
			Config: strings.Replace(config, `bootstrap_servers    = "kafka:9093"`, "", 1),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(testBGPResource, "kafka.bootstrap_servers"),
				resource.TestCheckNoResourceAttr(testBGPResource, "google_pubsub.metrics_bus.topic_id"),
			),
		}},
	})
}
