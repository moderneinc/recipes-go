/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */

package awssdkv2_test

import (
	"testing"

	"github.com/moderneinc/recipes-go/recipes/migration/awssdkv2"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/test"
)

func findSpec() *test.RecipeSpec {
	return test.NewRecipeSpec().WithRecipe(&awssdkv2.FindAwsSdkGoV1Usage{})
}

// The constructs with no mechanical v2 form are each reported with what
// replaces them, so a hand migration has the list. A package v2 dropped outright
// is called out at its import rather than at every reference to it.
func TestFindReportsUnmigratableConstructs(t *testing.T) {
	findSpec().RewriteRun(t,
		test.Golang(`
			package main

			import (
				"context"

				"github.com/aws/aws-sdk-go/aws/awserr"
				"github.com/aws/aws-sdk-go/aws/session"
				"github.com/aws/aws-sdk-go/service/s3"
			)

			func list(ctx context.Context) error {
				sess, err := session.NewSession()
				if err != nil {
					return err
				}
				svc := s3.New(sess)
				if err := svc.ListObjectsPages(&s3.ListObjectsInput{}, nil); err != nil {
					var aerr awserr.Error
					return aerr
				}
				return svc.WaitUntilBucketExists(&s3.HeadBucketInput{})
			}
		`, `
			package main

			import (
				"context"

				/*~~(v2 uses smithy's typed errors instead of `+"`awserr`"+`. Replace an assertion to `+"`awserr.Error`"+` with `+"`errors.As`"+` and a `+"`smithy.APIError`"+`.)~~>*/"github.com/aws/aws-sdk-go/aws/awserr"
				/*~~(v2 has no session. Load a config with `+"`github.com/aws/aws-sdk-go-v2/config.LoadDefaultConfig(ctx)`"+` and build the clients from it.)~~>*/"github.com/aws/aws-sdk-go/aws/session"
				/*~~(This import becomes `+"`github.com/aws/aws-sdk-go-v2/service/s3`"+` in v2.)~~>*/"github.com/aws/aws-sdk-go/service/s3"
			)

			func list(ctx context.Context) error {
				sess, err := /*~~(In v2, a config replaces the session. Load one with `+"`config.LoadDefaultConfig(ctx, config.WithRegion(region))`"+` and pass it to each client's `+"`NewFromConfig`"+`.)~~>*/session.NewSession()
				if err != nil {
					return err
				}
				svc := /*~~(v2 builds a client from a config, not a session. Replace `+"`New(sess)`"+` with `+"`NewFromConfig(cfg)`"+`.)~~>*/s3.New(sess)
				if err := /*~~(v2 has a paginator instead of `+"`ListObjectsPages`"+`. Create one with `+"`NewListObjectsPaginator(client, params)`"+` and loop while `+"`HasMorePages()`"+` is true.)~~>*/svc.ListObjectsPages(&s3.ListObjectsInput{}, nil); err != nil {
					var aerr awserr.Error
					return aerr
				}
				return /*~~(In v2, waiters are types. Create a `+"`BucketExistsWaiter`"+` and call `+"`Wait(ctx, params, maxWait)`"+` on it instead of `+"`WaitUntilBucketExists`"+`.)~~>*/svc.WaitUntilBucketExists(&s3.HeadBucketInput{})
			}
		`),
	)
}

// No AWS SDK import: nothing reported.
func TestFindQuietOnUnrelatedFile(t *testing.T) {
	findSpec().RewriteRun(t,
		test.Golang(`
			package main

			import "context"

			func run(ctx context.Context) {}
		`),
	)
}

// A sub-package v2 moved or dropped is reported with where it went, not as a
// service the manifest does not know.
func TestFindReportsRelocatedSubpackages(t *testing.T) {
	findSpec().RewriteRun(t,
		test.Golang(`
			package main

			import (
				_ "github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
				_ "github.com/aws/aws-sdk-go/service/dynamodb/expression"
				_ "github.com/aws/aws-sdk-go/service/rds/rdsutils"
				_ "github.com/aws/aws-sdk-go/service/s3/s3crypto"
			)
		`, `
			package main

			import (
				/*~~(This import moves to a port of the package generated under `+"`internal/awscompat/dynamodbattribute`"+`, which stores and reads items as v1 did. v2's own `+"`attributevalue`"+` ignores `+"`json`"+` struct tags and stores empty values as they are, where v1 stored `+"`NULL`"+`. If a type implements v1's `+"`Marshaler`"+` or `+"`Unmarshaler`"+`, the package that declares the type stays on v1.)~~>*/_ "github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
				/*~~(This import becomes `+"`github.com/aws/aws-sdk-go-v2/feature/dynamodb/expression`"+` in v2.)~~>*/_ "github.com/aws/aws-sdk-go/service/dynamodb/expression"
				/*~~(This import becomes `+"`github.com/aws/aws-sdk-go-v2/feature/rds/auth`"+` in v2.)~~>*/_ "github.com/aws/aws-sdk-go/service/rds/rdsutils"
				/*~~(`+"`s3crypto`"+` has no v2 package. Move to `+"`github.com/aws/amazon-s3-encryption-client-go/v3`"+`, whose default policy reads and writes the same format as v1's V2 client. Set `+"`EnableLegacyUnauthenticatedModes`"+` to read objects that v1's original client wrote. Move on to v4's key-committing format only once every reader of the bucket is on v3.)~~>*/_ "github.com/aws/aws-sdk-go/service/s3/s3crypto"
			)
		`),
	)
}

// The connection-string builder is the part of rdsutils v2 dropped, so it is
// called out where it is used, with what to write instead.
func TestFindReportsRdsConnectionStringBuilder(t *testing.T) {
	findSpec().RewriteRun(t,
		test.Golang(`
			package main

			import (
				"github.com/aws/aws-sdk-go/aws/credentials"
				"github.com/aws/aws-sdk-go/service/rds/rdsutils"
			)

			func dsn(creds *credentials.Credentials) (string, error) {
				return rdsutils.NewConnectionStringBuilder("db:3306", "us-east-1", "app", "orders", creds).Build()
			}
		`, `
			package main

			import (
				/*~~(This import becomes `+"`github.com/aws/aws-sdk-go-v2/credentials`"+` in v2.)~~>*/"github.com/aws/aws-sdk-go/aws/credentials"
				/*~~(This import becomes `+"`github.com/aws/aws-sdk-go-v2/feature/rds/auth`"+` in v2.)~~>*/"github.com/aws/aws-sdk-go/service/rds/rdsutils"
			)

			func dsn(creds *credentials.Credentials) (string, error) {
				return /*~~(v2 has no `+"`rdsutils.NewConnectionStringBuilder`"+`. Build the DSN by hand, with the token from `+"`github.com/aws/aws-sdk-go-v2/feature/rds/auth.BuildAuthToken`"+` as the password. Set the `+"`tls`"+` and `+"`allowCleartextPasswords`"+` parameters too, as v1's builder did.)~~>*/rdsutils.NewConnectionStringBuilder("db:3306", "us-east-1", "app", "orders", creds).Build()
			}
		`),
	)
}
