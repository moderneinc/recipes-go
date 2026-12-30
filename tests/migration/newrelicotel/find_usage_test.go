/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package newrelicotel_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/migration/newrelicotel"
	"github.com/moderneinc/recipes-go/recipes/migration/newrelicotel/otelexportdata"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/exportdata"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
	"github.com/stretchr/testify/require"
)

// Verify names an unreadable blob directly, where the attribution sweep in
// tests/ reports it as a missing type on every emitted recording.
// See CLAUDE.md: Type Attribution for how to regenerate.
func TestOtelExportDataIsReadable(t *testing.T) {
	require.NoError(t, exportdata.Verify(otelexportdata.FS, otelexportdata.Paths...))
}

func findSpec() *test.RecipeSpec {
	return test.NewRecipeSpec().WithRecipe(&newrelicotel.FindNewRelicTelemetrySdkUsage{})
}

// bcneng/candebot's harvester construction: none of it has a one-to-one
// OpenTelemetry form, so each option is reported with what replaces it.
func TestFindHarvesterConstruction(t *testing.T) {
	findSpec().RewriteRun(t,
		test.Golang(`
			package bot

			import "github.com/newrelic/newrelic-telemetry-sdk-go/telemetry"

			func newHarvester(key, version string) (*telemetry.Harvester, error) {
				return telemetry.NewHarvester(
					telemetry.ConfigAPIKey(key),
					telemetry.ConfigCommonAttributes(map[string]interface{}{
						"candebot_version": version,
					}),
				)
			}
		`, `
			package bot

			import "github.com/newrelic/newrelic-telemetry-sdk-go/telemetry"

			func newHarvester(key, version string) (*/*~~(A `+"`telemetry.Harvester`"+` is a provider, an exporter and a batcher in one. Hold a `+"`metric.Meter`"+` here instead, and a `+"`trace.Tracer`"+` if this code records spans. The process should own the `+"`sdkmetric.MeterProvider`"+`.)~~>*/telemetry.Harvester, error) {
				return /*~~(OpenTelemetry has no single counterpart to `+"`telemetry.NewHarvester`"+`. Build an OTLP exporter with `+"`go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc`"+` and give it to `+"`sdkmetric.NewMeterProvider`"+` through a `+"`PeriodicReader`"+`. Then register the provider with `+"`otel.SetMeterProvider`"+`.)~~>*/telemetry.NewHarvester(
					/*~~(The API key becomes the `+"`api-key`"+` header, which you set with `+"`otlpmetricgrpc.WithHeaders`"+` on the exporter.)~~>*/telemetry.ConfigAPIKey(key),
					/*~~(In OpenTelemetry, common attributes belong to the resource. Build it with `+"`resource.WithAttributes(...)`"+` and pass it to `+"`sdkmetric.WithResource`"+`.)~~>*/telemetry.ConfigCommonAttributes(map[string]interface{}{
						"candebot_version": version,
					}),
				)
			}
		`),
	)
}

// devopsext/sre records spans and logs off the same harvester; neither has a
// mechanical rewrite, so both are reported.
func TestFindSpanAndLogRecording(t *testing.T) {
	findSpec().RewriteRun(t,
		test.Golang(`
			package provider

			import "github.com/newrelic/newrelic-telemetry-sdk-go/telemetry"

			type nrTracer struct {
				harvester *telemetry.Harvester
			}

			func (n *nrTracer) emit(span telemetry.Span, message string) {
				_ = n.harvester.RecordSpan(span)
				_ = n.harvester.RecordLog(telemetry.Log{Message: message})
				n.harvester.HarvestNow(nil)
			}
		`, `
			package provider

			import "github.com/newrelic/newrelic-telemetry-sdk-go/telemetry"

			type nrTracer struct {
				harvester */*~~(A `+"`telemetry.Harvester`"+` is a provider, an exporter and a batcher in one. Hold a `+"`metric.Meter`"+` here instead, and a `+"`trace.Tracer`"+` if this code records spans. The process should own the `+"`sdkmetric.MeterProvider`"+`.)~~>*/telemetry.Harvester
			}

			func (n *nrTracer) emit(span /*~~(An OpenTelemetry span replaces `+"`telemetry.Span`"+`. Start it with `+"`tracer.Start`"+` and finish it with `+"`span.End`"+`.)~~>*/telemetry.Span, message string) {
				_ = /*~~(This records a span after the work is done, with an explicit `+"`ID`"+`, `+"`ParentID`"+` and `+"`Duration`"+`. In OpenTelemetry, call `+"`tracer.Start(ctx, name)`"+` before the work and `+"`span.End()`"+` after it. The SDK derives the IDs and the duration.)~~>*/n.harvester.RecordSpan(span)
				_ = /*~~(`+"`telemetry.Log`"+` becomes a `+"`log.Record`"+`, which you emit through `+"`go.opentelemetry.io/otel/log`"+`.)~~>*/n.harvester.RecordLog(/*~~(`+"`telemetry.Log`"+` becomes a `+"`log.Record`"+`, which you emit through `+"`go.opentelemetry.io/otel/log`"+`.)~~>*/telemetry.Log{Message: message})
				/*~~(Call `+"`ForceFlush`"+` on the `+"`sdkmetric.MeterProvider`"+` instead of `+"`HarvestNow`"+`.)~~>*/n.harvester.HarvestNow(nil)
			}
		`),
	)
}

// No telemetry import: nothing reported.
func TestFindQuietOnUnrelatedFile(t *testing.T) {
	findSpec().RewriteRun(t,
		test.Golang(`
			package app

			import "context"

			func tick(ctx context.Context) {}
		`),
	)
}
