package main

import (
	"fmt"
	"net/url"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	acm "github.com/aws/aws-cdk-go/awscdk/v2/awscertificatemanager"
	cf "github.com/aws/aws-cdk-go/awscdk/v2/awscloudfront"
	origins "github.com/aws/aws-cdk-go/awscdk/v2/awscloudfrontorigins"
	cognito "github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	iam "github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	lambda "github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	r53 "github.com/aws/aws-cdk-go/awscdk/v2/awsroute53"
	r53targets "github.com/aws/aws-cdk-go/awscdk/v2/awsroute53targets"
	s3 "github.com/aws/aws-cdk-go/awscdk/v2/awss3"
	secrets "github.com/aws/aws-cdk-go/awscdk/v2/awssecretsmanager"
	ssm "github.com/aws/aws-cdk-go/awscdk/v2/awsssm"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

// EdgeConfigParameter is read by edge-auth/index.js. Lambda@Edge has no
// environment variables, so the function looks its settings up at cold start.
const EdgeConfigParameter = "/study/edge-auth/config"

func strs(v ...string) *[]*string {
	out := make([]*string, len(v))
	for i := range v {
		out[i] = jsii.String(v[i])
	}
	return &out
}

func NewStudyStack(scope constructs.Construct, id string, props *awscdk.StackProps, cfg Config) awscdk.Stack {
	stack := awscdk.NewStack(scope, &id, props)
	siteURL := "https://" + cfg.DomainName
	region := "us-east-1"

	// ---------------------------------------------------------------- storage
	// Private bucket: no public access, TLS only, readable only by CloudFront (OAC).
	bucket := s3.NewBucket(stack, jsii.String("SiteBucket"), &s3.BucketProps{
		BlockPublicAccess: s3.BlockPublicAccess_BLOCK_ALL(),
		Encryption:        s3.BucketEncryption_S3_MANAGED,
		EnforceSSL:        jsii.Bool(true),
		ObjectOwnership:   s3.ObjectOwnership_BUCKET_OWNER_ENFORCED,
		Versioned:         jsii.Bool(true),
		LifecycleRules: &[]*s3.LifecycleRule{{
			NoncurrentVersionExpiration: awscdk.Duration_Days(jsii.Number(90)),
		}},
		RemovalPolicy: awscdk.RemovalPolicy_RETAIN,
	})

	// ----------------------------------------------------------------- sign-in
	// One admin user, no self sign-up, TOTP MFA required.
	pool := cognito.NewUserPool(stack, jsii.String("Users"), &cognito.UserPoolProps{
		SelfSignUpEnabled:   jsii.Bool(false),
		SignInAliases:       &cognito.SignInAliases{Email: jsii.Bool(true)},
		SignInCaseSensitive: jsii.Bool(false),
		Mfa:                 cognito.Mfa_REQUIRED,
		MfaSecondFactor:     &cognito.MfaSecondFactor{Otp: jsii.Bool(true), Sms: jsii.Bool(false)},
		PasswordPolicy: &cognito.PasswordPolicy{
			MinLength:        jsii.Number(14),
			RequireLowercase: jsii.Bool(true),
			RequireUppercase: jsii.Bool(true),
			RequireDigits:    jsii.Bool(true),
			RequireSymbols:   jsii.Bool(false),
		},
		StandardAttributes: &cognito.StandardAttributes{
			Email: &cognito.StandardAttribute{Required: jsii.Bool(true), Mutable: jsii.Bool(true)},
		},
		AccountRecovery:    cognito.AccountRecovery_EMAIL_ONLY,
		DeletionProtection: jsii.Bool(true),
		RemovalPolicy:      awscdk.RemovalPolicy_RETAIN,
	})

	pool.AddDomain(jsii.String("HostedUi"), &cognito.UserPoolDomainOptions{
		CognitoDomain: &cognito.CognitoDomainOptions{DomainPrefix: jsii.String(cfg.AuthDomainPrefix)},
	})
	authDomain := fmt.Sprintf("%s.auth.%s.amazoncognito.com", cfg.AuthDomainPrefix, region)

	client := pool.AddClient(jsii.String("SiteClient"), &cognito.UserPoolClientOptions{
		GenerateSecret: jsii.Bool(false),
		OAuth: &cognito.OAuthSettings{
			Flows:        &cognito.OAuthFlows{AuthorizationCodeGrant: jsii.Bool(true)},
			Scopes:       &[]cognito.OAuthScope{cognito.OAuthScope_OPENID(), cognito.OAuthScope_EMAIL(), cognito.OAuthScope_PROFILE()},
			CallbackUrls: strs(siteURL),
			LogoutUrls:   strs(siteURL + "/"),
		},
		SupportedIdentityProviders: &[]cognito.UserPoolClientIdentityProvider{cognito.UserPoolClientIdentityProvider_COGNITO()},
		PreventUserExistenceErrors: jsii.Bool(true),
		EnableTokenRevocation:      jsii.Bool(true),
		IdTokenValidity:            awscdk.Duration_Hours(jsii.Number(1)),
		AccessTokenValidity:        awscdk.Duration_Hours(jsii.Number(1)),
		RefreshTokenValidity:       awscdk.Duration_Days(jsii.Number(30)),
	})

	// Cognito emails a temporary password to this address on first deploy.
	cognito.NewCfnUserPoolUser(stack, jsii.String("AdminUser"), &cognito.CfnUserPoolUserProps{
		UserPoolId: pool.UserPoolId(),
		Username:   jsii.String(cfg.AdminEmail),
		UserAttributes: &[]*cognito.CfnUserPoolUser_AttributeTypeProperty{
			{Name: jsii.String("email"), Value: jsii.String(cfg.AdminEmail)},
			{Name: jsii.String("email_verified"), Value: jsii.String("true")},
		},
		DesiredDeliveryMediums: strs("EMAIL"),
	})

	// ------------------------------------------------------- edge auth function
	// Signs the CSRF "state" nonce so a login response can't be forged.
	csrfSecret := secrets.NewSecret(stack, jsii.String("CsrfSigningSecret"), &secrets.SecretProps{
		Description: jsii.String("Signs the OAuth state nonce for the study site's edge sign-in"),
		GenerateSecretString: &secrets.SecretStringGenerator{
			PasswordLength:     jsii.Number(64),
			ExcludePunctuation: jsii.Bool(true),
		},
	})

	logoutRedirect := fmt.Sprintf("https://%s/logout?client_id=%%s&logout_uri=%s", authDomain, url.QueryEscape(siteURL+"/"))
	edgeConfig := ssm.NewStringParameter(stack, jsii.String("EdgeAuthConfig"), &ssm.StringParameterProps{
		ParameterName: jsii.String(EdgeConfigParameter),
		Description:   jsii.String("Settings for the study site's Lambda@Edge sign-in (no secrets)"),
		StringValue: stack.ToJsonString(map[string]interface{}{
			"region":         region,
			"userPoolId":     pool.UserPoolId(),
			"clientId":       client.UserPoolClientId(),
			"userPoolDomain": authDomain,
			"logoutRedirect": logoutRedirect, // %s is replaced with clientId by the function
			"csrfSecretArn":  csrfSecret.SecretArn(),
		}, nil),
	})

	edgeRole := iam.NewRole(stack, jsii.String("EdgeAuthRole"), &iam.RoleProps{
		AssumedBy: iam.NewCompositePrincipal(
			iam.NewServicePrincipal(jsii.String("lambda.amazonaws.com"), nil),
			iam.NewServicePrincipal(jsii.String("edgelambda.amazonaws.com"), nil),
		),
		ManagedPolicies: &[]iam.IManagedPolicy{
			iam.ManagedPolicy_FromAwsManagedPolicyName(jsii.String("service-role/AWSLambdaBasicExecutionRole")),
		},
		Description: jsii.String("Lambda@Edge sign-in for the study site"),
	})
	edgeConfig.GrantRead(edgeRole)
	csrfSecret.GrantRead(edgeRole, nil)

	// Bundled by the "build" step in cdk.json (edge-auth: npm ci && npm run build).
	edgeFn := lambda.NewFunction(stack, jsii.String("EdgeAuth"), &lambda.FunctionProps{
		Runtime:     lambda.Runtime_NODEJS_24_X(),
		Handler:     jsii.String("index.handler"),
		Code:        lambda.Code_FromAsset(jsii.String("edge-auth/dist"), nil),
		MemorySize:  jsii.Number(128),
		Timeout:     awscdk.Duration_Seconds(jsii.Number(5)),
		Role:        edgeRole,
		Description: jsii.String("Cognito sign-in check for the study site (viewer request)"),
	})

	// --------------------------------------------------------------- TLS + DNS
	var zone r53.IHostedZone
	var cert acm.ICertificate
	if cfg.HostedZoneID != "" {
		zone = r53.HostedZone_FromHostedZoneAttributes(stack, jsii.String("Zone"), &r53.HostedZoneAttributes{
			HostedZoneId: jsii.String(cfg.HostedZoneID),
			ZoneName:     jsii.String(cfg.HostedZoneName),
		})
	}
	if cfg.CertificateArn != "" {
		cert = acm.Certificate_FromCertificateArn(stack, jsii.String("Cert"), jsii.String(cfg.CertificateArn))
	} else {
		cert = acm.NewCertificate(stack, jsii.String("Cert"), &acm.CertificateProps{
			DomainName: jsii.String(cfg.DomainName),
			Validation: acm.CertificateValidation_FromDns(zone),
		})
	}

	// ------------------------------------------------------------------- CDN
	dist := cf.NewDistribution(stack, jsii.String("Cdn"), &cf.DistributionProps{
		DefaultBehavior: &cf.BehaviorOptions{
			Origin:                origins.S3BucketOrigin_WithOriginAccessControl(bucket, nil),
			ViewerProtocolPolicy:  cf.ViewerProtocolPolicy_REDIRECT_TO_HTTPS,
			AllowedMethods:        cf.AllowedMethods_ALLOW_GET_HEAD(),
			CachePolicy:           cf.CachePolicy_CACHING_OPTIMIZED(),
			ResponseHeadersPolicy: cf.ResponseHeadersPolicy_SECURITY_HEADERS(),
			EdgeLambdas: &[]*cf.EdgeLambda{{
				FunctionVersion: edgeFn.CurrentVersion(),
				EventType:       cf.LambdaEdgeEventType_VIEWER_REQUEST,
			}},
		},
		DefaultRootObject:      jsii.String("index.html"),
		DomainNames:            strs(cfg.DomainName),
		Certificate:            cert,
		MinimumProtocolVersion: cf.SecurityPolicyProtocol_TLS_V1_2_2025,
		HttpVersion:            cf.HttpVersion_HTTP2_AND_3,
		PriceClass:             cf.PriceClass_PRICE_CLASS_100,
		Comment:                jsii.String("Study flip cards"),
	})

	if zone != nil {
		target := r53.RecordTarget_FromAlias(r53targets.NewCloudFrontTarget(dist))
		r53.NewARecord(stack, jsii.String("AliasA"), &r53.ARecordProps{Zone: zone, RecordName: jsii.String(cfg.DomainName), Target: target})
		r53.NewAaaaRecord(stack, jsii.String("AliasAAAA"), &r53.AaaaRecordProps{Zone: zone, RecordName: jsii.String(cfg.DomainName), Target: target})
	} else {
		awscdk.NewCfnOutput(stack, jsii.String("CnameTarget"), &awscdk.CfnOutputProps{
			Value:       dist.DistributionDomainName(),
			Description: jsii.String("Create a CNAME from your domain to this name at your DNS provider"),
		})
	}

	// ---------------------------------------------------- GitHub deploy access
	// GitHub Actions gets short-lived credentials through OIDC: no stored keys.
	var providerArn *string
	if cfg.OIDCProviderArn != "" {
		providerArn = jsii.String(cfg.OIDCProviderArn)
	} else {
		provider := iam.NewOidcProviderNative(stack, jsii.String("GitHubOidc"), &iam.OidcProviderNativeProps{
			Url:       jsii.String("https://token.actions.githubusercontent.com"),
			ClientIds: strs("sts.amazonaws.com"),
		})
		providerArn = provider.OidcProviderArn()
	}

	deployRole := iam.NewRole(stack, jsii.String("GitHubDeployRole"), &iam.RoleProps{
		AssumedBy: iam.NewWebIdentityPrincipal(providerArn, &map[string]interface{}{
			"StringEquals": map[string]interface{}{
				"token.actions.githubusercontent.com:aud": "sts.amazonaws.com",
				"token.actions.githubusercontent.com:sub": fmt.Sprintf("repo:%s:ref:refs/heads/%s", cfg.GitHubRepo, cfg.GitHubBranch),
			},
		}),
		MaxSessionDuration: awscdk.Duration_Hours(jsii.Number(1)),
		Description:        jsii.String(fmt.Sprintf("Deploys the study site from %s (%s)", cfg.GitHubRepo, cfg.GitHubBranch)),
	})
	deployRole.AddToPolicy(iam.NewPolicyStatement(&iam.PolicyStatementProps{
		Actions:   strs("s3:ListBucket"),
		Resources: &[]*string{bucket.BucketArn()},
	}))
	deployRole.AddToPolicy(iam.NewPolicyStatement(&iam.PolicyStatementProps{
		Actions:   strs("s3:GetObject", "s3:PutObject", "s3:DeleteObject"),
		Resources: &[]*string{bucket.ArnForObjects(jsii.String("*"))},
	}))
	dist.GrantCreateInvalidation(deployRole)

	// ---------------------------------------------------------------- outputs
	out := func(id, desc string, v *string) {
		awscdk.NewCfnOutput(stack, jsii.String(id), &awscdk.CfnOutputProps{Value: v, Description: jsii.String(desc)})
	}
	out("SiteUrl", "Open this to sign in", jsii.String(siteURL))
	out("BucketName", "GitHub variable SITE_BUCKET", bucket.BucketName())
	out("DistributionId", "GitHub variable CF_DISTRIBUTION_ID", dist.DistributionId())
	out("DeployRoleArn", "GitHub variable AWS_DEPLOY_ROLE_ARN", deployRole.RoleArn())
	out("UserPoolId", "Cognito user pool", pool.UserPoolId())

	return stack
}
