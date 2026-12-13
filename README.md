# Study

Self-study tools for the math and science behind electrical and robotics engineering, deployed to a private, sign-in-protected site on AWS.

## Formula flip cards (`site/index.html`)

A single, self-contained page. It also works opened straight from disk, offline.

- **88 formulas** in nine decks: algebra, trigonometry, calculus, series, differential equations, linear algebra, probability, number theory, and circuits & physics. Every formula is typeset with KaTeX, which is bundled into the file.
- **Spaced repetition:** flip a card, rate it Again, Hard or Got it, and weaker cards come back sooner. Each card moves through levels 0 to 5.
- **Reference card for every formula:** what it's for, what each symbol means, a worked example with real numbers, and the common pitfall.
- **Topic pages** from the EE & robotics study map: what each topic builds on and leads to, its formulas, and a drill for just that topic.
- **Reverse mode, custom cards and a reference sheet.**

Keyboard: `Space` flip · `1` again · `2` hard · `3` got it · `S` skip · `R` reference card · `Esc` close.

Progress and custom cards are saved in the browser's local storage, per device and per address.

### Adding formulas

The cards live in two plain-text blocks near the bottom of `site/index.html`:

- `<script type="text/plain" id="data">` holds the cards, one per line: `Name @@ LaTeX @@ note`. A line starting with `# ` begins a new deck.
- `<script type="text/plain" id="refdata">` holds the reference cards. Each starts with `@ Name` (matching a card), followed by `use:`, `sym: latex :: meaning`, `ex:` (text, with `$…$` for inline math), `eq:` (a displayed equation) and `pit:` lines.

## Hosting on AWS

```
GitHub (push to main) ──OIDC──▶ IAM deploy role ──▶ S3 (private) ◀──OAC── CloudFront ◀── you
                                                                         │
                                                       Lambda@Edge: Cognito sign-in (MFA)
```

- **S3:** private bucket, Block Public Access on, TLS only, versioned. Only CloudFront can read it, through Origin Access Control.
- **CloudFront:** your domain, ACM certificate, TLS 1.2+ (2025 policy), HTTP/2 and 3, AWS's managed security headers.
- **Sign-in:** a Lambda@Edge viewer-request function ([awslabs/cognito-at-edge](https://github.com/awslabs/cognito-at-edge)) checks for a valid Cognito session on every request, or sends you to the Cognito hosted sign-in page. One user, no self sign-up, TOTP MFA required, PKCE plus a signed CSRF nonce on the login flow. Visit `/logout` to sign out.
- **Deploys:** GitHub Actions exchanges an OIDC token for a one-hour session on a role that trusts only `repo:robjeffries/study:ref:refs/heads/main`. That role can write only to this bucket and invalidate only this distribution. No AWS keys are stored in GitHub.
- **Infrastructure:** AWS CDK in Go (`infra/`). The edge function is Node.js, because Lambda@Edge supports only Node.js and Python.

Everything is deployed in `us-east-1`, where CloudFront certificates and Lambda@Edge functions must live.

### Cost

Pay-per-use, with no subscription. At one person's usage, expect well under US$1 a month: the Secrets Manager secret is US$0.40 a month, and S3, CloudFront, Lambda@Edge and Cognito are pennies or inside their free tiers. A Route 53 hosted zone, if you don't already have one for the domain, is US$0.50 a month.

### One-time setup

You need the AWS CLI signed in to your account, Go 1.24+, Node.js 22+, and the CDK CLI (`npm i -g aws-cdk`).

1. **Fill in `infra/cdk.json`:**
   - `domainName`: for example `study.yourdomain.com`.
   - `adminEmail`: the address that will sign in. Cognito emails it a temporary password.
   - DNS in Route 53: set `hostedZoneId` and `hostedZoneName`. The certificate and DNS records are created for you.
   - DNS elsewhere: leave those empty, create an ACM certificate for the domain in **us-east-1** yourself, put its ARN in `certificateArn`, and after deploying, add a CNAME to the `CnameTarget` output.
   - `authDomainPrefix`: must be unique across Cognito. Change it if the deploy says it's taken.
   - `githubOidcProviderArn`: only if your account already has a provider for `token.actions.githubusercontent.com` (an account can have only one).
2. **Deploy:**
   ```sh
   cd infra
   go mod tidy                   # first time only: records module checksums in go.sum
   cdk bootstrap aws://ACCOUNT_ID/us-east-1   # first time CDK is used in this account/region
   cdk deploy
   ```
3. **Point GitHub at it:** in the repo's Settings → Secrets and variables → Actions → **Variables**, add these from the deploy outputs:
   | Variable | Output |
   |---|---|
   | `AWS_DEPLOY_ROLE_ARN` | `DeployRoleArn` |
   | `SITE_BUCKET` | `BucketName` |
   | `CF_DISTRIBUTION_ID` | `DistributionId` |
4. **Publish:** run the **Deploy site** workflow (Actions tab → Run workflow), or push any change under `site/`.
5. **Sign in** at the `SiteUrl` output with the emailed temporary password. Cognito asks you to set a new password and scan a QR code with an authenticator app.

After that, every push to `main` that touches `site/` redeploys automatically.

### Checks

`Infra check` runs on every change under `infra/`: it bundles the edge function, vets and builds the Go app, and synthesizes the CloudFormation template with sample settings, without AWS credentials.
