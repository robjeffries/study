// Lambda@Edge viewer-request handler: lets a request through only with a valid
// Cognito session, otherwise sends the browser to the Cognito hosted sign-in.
//
// Lambda@Edge can't use environment variables, so settings come from SSM
// Parameter Store (and the CSRF signing key from Secrets Manager) in us-east-1,
// read once per container and cached.
const { Authenticator } = require('cognito-at-edge');
const { SSMClient, GetParameterCommand } = require('@aws-sdk/client-ssm');
const { SecretsManagerClient, GetSecretValueCommand } = require('@aws-sdk/client-secrets-manager');

const REGION = 'us-east-1';
const CONFIG_PARAMETER = '/study/edge-auth/config'; // keep in sync with EdgeConfigParameter in stack.go

let authenticator; // Promise<Authenticator>, shared across invocations in this container

async function createAuthenticator() {
  const ssm = new SSMClient({ region: REGION });
  const { Parameter } = await ssm.send(new GetParameterCommand({ Name: CONFIG_PARAMETER }));
  const cfg = JSON.parse(Parameter.Value);

  const sm = new SecretsManagerClient({ region: REGION });
  const { SecretString } = await sm.send(new GetSecretValueCommand({ SecretId: cfg.csrfSecretArn }));

  return new Authenticator({
    region: cfg.region,
    userPoolId: cfg.userPoolId,
    userPoolAppId: cfg.clientId,
    userPoolDomain: cfg.userPoolDomain,
    cookieExpirationDays: 30,
    httpOnly: true,
    sameSite: 'Lax',
    logLevel: 'error', // higher levels log tokens
    csrfProtection: { nonceSigningSecret: SecretString },
    logoutConfiguration: {
      logoutUri: '/logout',
      // Ends the Cognito session too, so the next visit asks for a password again.
      logoutRedirectUri: cfg.logoutRedirect.replace('%s', encodeURIComponent(cfg.clientId)),
    },
  });
}

exports.handler = async (event) => {
  if (!authenticator) {
    authenticator = createAuthenticator().catch((err) => {
      authenticator = undefined; // retry on the next request instead of caching the failure
      throw err;
    });
  }
  const request = event.Records[0].cf.request;
  if (request.uri.startsWith('/logout') && !request.headers.cookie) {
    request.headers.cookie = []; // the library expects a cookie header on logout
  }
  return (await authenticator).handle(event);
};
