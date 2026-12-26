/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package newrelicotel

import (
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// Reports every telemetry SDK construct with its OpenTelemetry counterpart.
type FindNewRelicTelemetrySdkUsage struct {
	recipe.Base
}

func (r *FindNewRelicTelemetrySdkUsage) Name() string {
	return "org.openrewrite.golang.migration.FindNewRelicTelemetrySdkUsage"
}
func (r *FindNewRelicTelemetrySdkUsage) DisplayName() string {
	return "Find `newrelic-telemetry-sdk-go` usage"
}
func (r *FindNewRelicTelemetrySdkUsage) Description() string {
	return "Mark every `github.com/newrelic/newrelic-telemetry-sdk-go/telemetry` construct with the OpenTelemetry Go SDK shape that replaces it, so the parts no recipe can move mechanically — the harvester wiring, spans, events and logs — are enumerated for a hand migration."
}
func (r *FindNewRelicTelemetrySdkUsage) Tags() []string {
	return []string{"search", "migration", "newrelic", "opentelemetry", "observability"}
}

func (r *FindNewRelicTelemetrySdkUsage) Editor() recipe.TreeVisitor {
	return visitor.Init(&findUsageVisitor{})
}

type findUsageVisitor struct {
	visitor.GoVisitor
	telemetryPkg string
}

func (v *findUsageVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	v.telemetryPkg = telemetryQualifier(cu)
	if v.telemetryPkg == "" {
		return cu
	}
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}

func (v *findUsageVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if mi.Name == nil {
		return mi
	}

	// A call on the telemetry package itself: the harvester constructor and its
	// Config options.
	if mi.Select == nil {
		return mi
	}
	if recv, ok := mi.Select.Element.(*java.Identifier); ok && recv.Name == v.telemetryPkg {
		if guidance := packageCallGuidance(mi.Name.Name); guidance != "" {
			return mi.WithMarkers(java.MarkupWarn(mi.Markers, guidance))
		}
		return mi
	}

	// A call on a harvester value, identified by the telemetry argument it takes
	// or by the name the SDK gives it.
	if guidance := harvesterCallGuidance(mi, v.telemetryPkg); guidance != "" {
		return mi.WithMarkers(java.MarkupWarn(mi.Markers, guidance))
	}
	return mi
}

func (v *findUsageVisitor) VisitFieldAccess(fa *java.FieldAccess, p any) java.J {
	fa = v.GoVisitor.VisitFieldAccess(fa, p).(*java.FieldAccess)
	target, ok := fa.Target.(*java.Identifier)
	if !ok || target.Name != v.telemetryPkg || fa.Name.Element == nil {
		return fa
	}
	guidance := typeGuidance(fa.Name.Element.Name)
	if guidance == "" {
		return fa
	}
	return fa.WithMarkers(java.MarkupWarn(fa.Markers, guidance))
}

// packageCallGuidance maps a telemetry package function to its OpenTelemetry
// equivalent.
func packageCallGuidance(name string) string {
	switch name {
	case "NewHarvester":
		return "OpenTelemetry has no single counterpart to `telemetry.NewHarvester`. Build an OTLP exporter with `go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc` and give it to `sdkmetric.NewMeterProvider` through a `PeriodicReader`. Then register the provider with `otel.SetMeterProvider`."
	case "ConfigAPIKey":
		return "The API key becomes the `api-key` header, which you set with `otlpmetricgrpc.WithHeaders` on the exporter."
	case "ConfigMetricsURLOverride", "ConfigSpansURLOverride", "ConfigEventsURLOverride", "ConfigLogsURLOverride":
		return "Set the endpoint with `otlpmetricgrpc.WithEndpoint` instead. New Relic takes OTLP data at `otlp.nr-data.net:4317`."
	case "ConfigCommonAttributes":
		return "In OpenTelemetry, common attributes belong to the resource. Build it with `resource.WithAttributes(...)` and pass it to `sdkmetric.WithResource`."
	case "ConfigHarvestPeriod":
		return "Set this interval with `sdkmetric.WithInterval` on the `PeriodicReader` instead."
	case "ConfigBasicErrorLogger", "ConfigBasicDebugLogger", "ConfigBasicAuditLogger":
		return "OpenTelemetry sends these diagnostics to the handler set with `otel.SetErrorHandler`. Use that instead of this logger option."
	}
	return ""
}

// harvesterCallGuidance maps a Harvester method to its OpenTelemetry
// equivalent. The receiver's type is unresolvable when the SDK is not on the
// parse classpath, so a call is recognised by the telemetry composite it is
// handed, falling back to the method name — which only reaches here in a file
// that imports the SDK.
func harvesterCallGuidance(mi *java.MethodInvocation, telemetryPkg string) string {
	args := realArgs(mi)
	kind := ""
	if len(args) == 1 {
		kind = compositeKind(args[0], telemetryPkg)
	}

	switch mi.Name.Name {
	case "RecordMetric":
		switch kind {
		case "Count":
			return "`telemetry.Count` becomes a `metric.Float64Counter`. The `MigrateNewRelicMetricRecording` recipe rewrites this call if its attributes and context allow it."
		case "Gauge":
			return "`telemetry.Gauge` becomes a `metric.Float64Gauge`. The `MigrateNewRelicMetricRecording` recipe rewrites this call if its attributes and context allow it."
		case "Summary":
			return "`telemetry.Summary` holds a count, sum, min and max that are already aggregated, and no OpenTelemetry instrument accepts that. Record each observation in a `metric.Float64Histogram` instead."
		}
		return "Get an OpenTelemetry instrument from a `metric.Meter` and record on that instead of calling `RecordMetric`."
	case "RecordSpan":
		return "This records a span after the work is done, with an explicit `ID`, `ParentID` and `Duration`. In OpenTelemetry, call `tracer.Start(ctx, name)` before the work and `span.End()` after it. The SDK derives the IDs and the duration."
	case "RecordEvent":
		return "No OpenTelemetry metric or trace matches `telemetry.Event`. Emit it as a log record with `go.opentelemetry.io/otel/log`, or as a span event with `span.AddEvent`."
	case "RecordLog":
		return "`telemetry.Log` becomes a `log.Record`, which you emit through `go.opentelemetry.io/otel/log`."
	case "HarvestNow":
		return "Call `ForceFlush` on the `sdkmetric.MeterProvider` instead of `HarvestNow`."
	case "MetricAggregator":
		return "OpenTelemetry instruments aggregate on their own, so `MetricAggregator` has no counterpart. Replace `ag.Count(name, attrs).Increment()` with `Float64Counter.Add`, and `ag.Gauge(name, attrs).Value(v)` with `Float64Gauge.Record`."
	}
	return ""
}

// typeGuidance maps a telemetry type reference to its OpenTelemetry equivalent.
func typeGuidance(name string) string {
	switch name {
	case "Harvester":
		return "A `telemetry.Harvester` is a provider, an exporter and a batcher in one. Hold a `metric.Meter` here instead, and a `trace.Tracer` if this code records spans. The process should own the `sdkmetric.MeterProvider`."
	case "Config":
		return "The settings in `telemetry.Config` move to the options of the `sdkmetric.MeterProvider` and the exporter."
	case "Metric":
		return "OpenTelemetry has no counterpart to the `telemetry.Metric` interface. You make each measurement through a typed instrument instead of passing a value to a recorder."
	case "MetricAggregator", "AggregatedCount", "AggregatedGauge", "AggregatedSummary":
		return "OpenTelemetry has no counterpart to the telemetry aggregator types, because its instruments aggregate on their own."
	case "Count":
		return "Use a `metric.Float64Counter` instead of `telemetry.Count`."
	case "Gauge":
		return "Use a `metric.Float64Gauge` instead of `telemetry.Gauge`."
	case "Summary":
		return "Use a `metric.Float64Histogram` instead of `telemetry.Summary`. Record each observation in it, not the aggregate."
	case "Span":
		return "An OpenTelemetry span replaces `telemetry.Span`. Start it with `tracer.Start` and finish it with `span.End`."
	case "Event":
		return "OpenTelemetry has no counterpart to `telemetry.Event`. Emit a log record or a span event instead."
	case "Log":
		return "`telemetry.Log` becomes a `log.Record`, which you emit through `go.opentelemetry.io/otel/log`."
	case "RequestFactory", "ClientOption":
		return "The telemetry request factories build New Relic ingest payloads directly. The OTLP exporter replaces them entirely."
	}
	return ""
}
