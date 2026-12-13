// Command infra deploys the study site: a private S3 bucket behind CloudFront,
// with Cognito sign-in enforced at the edge and a GitHub Actions deploy role.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"
)

// Config is read from the "context" block in cdk.json (or -c key=value).
type Config struct {
	DomainName       string // e.g. study.example.com
	HostedZoneID     string // Route 53 zone that holds DomainName (optional)
	HostedZoneName   string // e.g. example.com (required with HostedZoneID)
	CertificateArn   string // existing us-east-1 ACM cert (use when DNS is not in Route 53)
	AdminEmail       string // the one user who can sign in
	AuthDomainPrefix string // Cognito hosted UI prefix: <prefix>.auth.us-east-1.amazoncognito.com
	GitHubRepo       string // owner/repo allowed to deploy
	GitHubBranch     string // branch allowed to deploy
	OIDCProviderArn  string // existing GitHub OIDC provider ARN, if the account already has one
}

func context(app awscdk.App, key string) string {
	if v, ok := app.Node().TryGetContext(jsii.String(key)).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func loadConfig(app awscdk.App) Config {
	cfg := Config{
		DomainName:       context(app, "domainName"),
		HostedZoneID:     context(app, "hostedZoneId"),
		HostedZoneName:   context(app, "hostedZoneName"),
		CertificateArn:   context(app, "certificateArn"),
		AdminEmail:       context(app, "adminEmail"),
		AuthDomainPrefix: context(app, "authDomainPrefix"),
		GitHubRepo:       context(app, "githubRepo"),
		GitHubBranch:     context(app, "githubBranch"),
		OIDCProviderArn:  context(app, "githubOidcProviderArn"),
	}
	if cfg.GitHubBranch == "" {
		cfg.GitHubBranch = "main"
	}

	var problems []string
	if cfg.DomainName == "" || strings.HasSuffix(cfg.DomainName, "example.com") {
		problems = append(problems, "set domainName to your real domain")
	}
	if cfg.AdminEmail == "" || strings.HasSuffix(cfg.AdminEmail, "example.com") {
		problems = append(problems, "set adminEmail to the address that will sign in")
	}
	if cfg.AuthDomainPrefix == "" {
		problems = append(problems, "set authDomainPrefix")
	}
	if cfg.GitHubRepo == "" {
		problems = append(problems, "set githubRepo (owner/repo)")
	}
	if cfg.HostedZoneID == "" && cfg.CertificateArn == "" {
		problems = append(problems, "set hostedZoneId + hostedZoneName (Route 53), or certificateArn (DNS elsewhere)")
	}
	if cfg.HostedZoneID != "" && cfg.HostedZoneName == "" {
		problems = append(problems, "hostedZoneName is required with hostedZoneId")
	}
	if len(problems) > 0 {
		fmt.Fprintln(os.Stderr, "cdk.json context needs attention:\n  - "+strings.Join(problems, "\n  - "))
		os.Exit(1)
	}
	return cfg
}

func main() {
	defer jsii.Close()

	app := awscdk.NewApp(nil)
	cfg := loadConfig(app)

	env := &awscdk.Environment{Region: jsii.String("us-east-1")} // CloudFront certs and Lambda@Edge must live here
	if acct := os.Getenv("CDK_DEFAULT_ACCOUNT"); acct != "" {
		env.Account = jsii.String(acct)
	}

	NewStudyStack(app, "StudySite", &awscdk.StackProps{
		Env:         env,
		Description: jsii.String("Study flip cards: private S3 + CloudFront, Cognito sign-in at the edge, GitHub Actions deploy role"),
	}, cfg)

	app.Synth(nil)
}
