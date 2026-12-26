/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package awssdkv2

import (
	"strings"

	"github.com/moderneinc/recipes-go/recipes/migration/internal/pathswap"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

// Reports every aws-sdk-go v1 construct with its v2 counterpart.
type FindAwsSdkGoV1Usage struct {
	recipe.Base
}

func (r *FindAwsSdkGoV1Usage) Name() string {
	return "org.openrewrite.golang.migration.FindAwsSdkGoV1Usage"
}
func (r *FindAwsSdkGoV1Usage) DisplayName() string {
	return "Find `aws-sdk-go` v1 usage"
}
func (r *FindAwsSdkGoV1Usage) Description() string {
	return "Mark every `github.com/aws/aws-sdk-go` construct with the `aws-sdk-go-v2` shape that replaces it. AWS ended support for v1 in July 2025. The rewrite recipes cover the constructs with a faithful one-to-one v2 form; this reports those alongside the ones that need a hand migration — the `awserr` error matching, the page iterators and waiters that became types, and the service enums that moved to a `types` sub-package."
}
func (r *FindAwsSdkGoV1Usage) Tags() []string {
	return []string{"search", "migration", "aws"}
}

func (r *FindAwsSdkGoV1Usage) Editor() recipe.TreeVisitor {
	return visitor.Init(&findUsageVisitor{})
}

type findUsageVisitor struct {
	visitor.GoVisitor
	awsPkg         string
	sessionPkg     string
	credentialsPkg string
	rdsutilsPkg    string
	services       map[string]string
}

func (v *findUsageVisitor) VisitCompilationUnit(cu *golang.CompilationUnit, p any) java.J {
	if !importsV1(cu) {
		return cu
	}
	v.awsPkg = pathswap.Qualifier(cu, v1Aws)
	v.sessionPkg = pathswap.Qualifier(cu, v1Session)
	v.credentialsPkg = pathswap.Qualifier(cu, v1Credentials)
	v.rdsutilsPkg = pathswap.Qualifier(cu, v1Rdsutils)
	v.services = serviceImports(cu)
	return v.GoVisitor.VisitCompilationUnit(cu, p)
}

func (v *findUsageVisitor) VisitImport(imp *java.Import, p any) java.J {
	imp = v.GoVisitor.VisitImport(imp, p).(*java.Import)
	path := imp.Path()
	if reason, blocked := v1OnlyPackages[path]; blocked {
		return imp.WithMarkers(java.MarkupWarn(imp.Markers, reason))
	}
	if path == v1Request {
		return imp.WithMarkers(java.MarkupInfo(imp.Markers,
			"In v2, a session's `Send` and `UnmarshalError` handlers become smithy middleware on the config's `APIOptions`. The rest of the request plumbing has no v2 counterpart."))
	}
	if path == v1DynamodbAttribute {
		return imp.WithMarkers(java.MarkupInfo(imp.Markers,
			"This import moves to a port of the package generated under `"+attributePortDir+"`, which stores and reads items as v1 did. v2's own `attributevalue` ignores `json` struct tags and stores empty values as they are, where v1 stored `NULL`. If a type implements v1's `Marshaler` or `Unmarshaler`, the package that declares the type stays on v1."))
	}
	if path == v1Awserr {
		return imp.WithMarkers(java.MarkupInfo(imp.Markers,
			"v2 uses smithy's typed errors instead of `awserr`. Replace an assertion to `awserr.Error` with `errors.As` and a `smithy.APIError`."))
	}
	if newPath, ok := MapPath(path); ok {
		if path == v1Session {
			return imp.WithMarkers(java.MarkupWarn(imp.Markers,
				"v2 has no session. Load a config with `"+v2Config+".LoadDefaultConfig(ctx)` and build the clients from it."))
		}
		return imp.WithMarkers(java.MarkupInfo(imp.Markers, "This import becomes `"+newPath+"` in v2."))
	}
	if underV1(path) {
		return imp.WithMarkers(java.MarkupWarn(imp.Markers,
			"This package has no known counterpart in `aws-sdk-go-v2`."))
	}
	return imp
}

func (v *findUsageVisitor) VisitMethodInvocation(mi *java.MethodInvocation, p any) java.J {
	mi = v.GoVisitor.VisitMethodInvocation(mi, p).(*java.MethodInvocation)
	if mi.Name == nil {
		return mi
	}
	name := mi.Name.Name

	if helper, ok := qualifiedCall(mi, v.awsPkg); ok {
		if renamed, isHelper := valueHelperRenames[helper]; isHelper {
			return mi.WithMarkers(java.MarkupInfo(mi.Markers, "v2 renamed `aws."+helper+"` to `aws."+renamed+"`."))
		}
		return mi
	}

	if sessionCall, ok := qualifiedCall(mi, v.sessionPkg); ok {
		return mi.WithMarkers(java.MarkupWarn(mi.Markers, sessionGuidance(sessionCall)))
	}

	if rdsCall, ok := qualifiedCall(mi, v.rdsutilsPkg); ok && rdsCall != buildAuthToken {
		return mi.WithMarkers(java.MarkupWarn(mi.Markers,
			"v2 has no `rdsutils."+rdsCall+"`. Build the DSN by hand, with the token from `"+v2RdsAuth+".BuildAuthToken` as the password. "+
				"Set the `tls` and `allowCleartextPasswords` parameters too, as v1's builder did."))
	}

	if credCall, ok := qualifiedCall(mi, v.credentialsPkg); ok && credCall == "NewStaticCredentials" {
		return mi.WithMarkers(java.MarkupInfo(mi.Markers,
			"In v2, this is `credentials.NewStaticCredentialsProvider`."))
	}

	// A client constructor on a service package.
	if _, ok := v.serviceCall(mi); ok && name == "New" {
		return mi.WithMarkers(java.MarkupInfo(mi.Markers,
			"v2 builds a client from a config, not a session. Replace `New(sess)` with `NewFromConfig(cfg)`."))
	}

	// An operation on a client value.
	if guidance := operationGuidance(name); guidance != "" {
		return mi.WithMarkers(java.MarkupWarn(mi.Markers, guidance))
	}
	return mi
}

func (v *findUsageVisitor) VisitFieldAccess(fa *java.FieldAccess, p any) java.J {
	fa = v.GoVisitor.VisitFieldAccess(fa, p).(*java.FieldAccess)

	if name, ok := qualifiedRef(fa, v.awsPkg); ok {
		if name == "Config" {
			return fa.WithMarkers(java.MarkupWarn(fa.Markers,
				"In v2 you load an `aws.Config` instead of constructing one. Its `Region` is a `string`, where v1 had a `*string`."))
		}
		if !awsPackageSurvivors[name] && valueHelperRenames[name] == "" {
			return fa.WithMarkers(java.MarkupWarn(fa.Markers, "v2 changed or removed `aws."+name+"`."))
		}
		return fa
	}

	for local, service := range v.services {
		name, ok := qualifiedRef(fa, local)
		if !ok {
			continue
		}
		if isInputOrOutputShape(name) || name == "New" {
			return fa
		}
		return fa.WithMarkers(java.MarkupWarn(fa.Markers,
			"v2 moved `"+service+"."+name+"` to `"+v2ServicePath(service)+"/types`."))
	}
	return fa
}

// serviceCall reports whether mi is called on an imported v1 service package,
// returning the service's short name.
func (v *findUsageVisitor) serviceCall(mi *java.MethodInvocation) (string, bool) {
	if mi.Select == nil {
		return "", false
	}
	recv, ok := mi.Select.Element.(*java.Identifier)
	if !ok {
		return "", false
	}
	service, ok := v.services[recv.Name]
	return service, ok
}

func sessionGuidance(call string) string {
	switch call {
	case "Must":
		return "v2 has no `session.Must`. `config.LoadDefaultConfig` returns an error, so handle it instead of panicking."
	case "NewSession", "New", "NewSessionWithOptions":
		return "In v2, a config replaces the session. Load one with `config.LoadDefaultConfig(ctx, config.WithRegion(region))` and pass it to each client's `NewFromConfig`."
	}
	return "The v1 session has no v2 counterpart. Load a config with `config.LoadDefaultConfig(ctx)` instead."
}

// operationGuidance describes the v2 form of a v1 operation-shaped call.
func operationGuidance(name string) string {
	if strings.HasPrefix(name, waiterPrefix) {
		waiter := strings.TrimSuffix(strings.TrimPrefix(name, waiterPrefix), "WithContext") + "Waiter"
		return "In v2, waiters are types. Create a `" + waiter + "` and call `Wait(ctx, params, maxWait)` on it instead of `" + name + "`."
	}
	for _, suffix := range blockedCallSuffixes {
		if strings.HasSuffix(name, suffix) && name != suffix {
			base := strings.TrimSuffix(name, suffix)
			return "v2 has a paginator instead of `" + name + "`. Create one with `New" + base + "Paginator(client, params)` and loop while `HasMorePages()` is true."
		}
	}
	if strings.HasSuffix(name, "WithContext") && name != "WithContext" {
		return "Every v2 operation takes a context, so `" + name + "` is now `" + strings.TrimSuffix(name, "WithContext") + "`."
	}
	return ""
}
