const { test, expect } = require('@playwright/test');

const portal = process.env.PORTAL_URL;
test.skip(!portal, 'Set PORTAL_URL to run the full Portal login check.');
test.use({
  launchOptions: process.env.CHROME_BIN ? { executablePath: process.env.CHROME_BIN } : {},
});

test('Portal login goes through Keycloak and returns an authenticated provider session', async ({ page }) => {
  const issuer = process.env.OIDC_ISSUER || 'http://keycloak.localtest.me:9081/auth/realms/master';
  await page.goto(portal);
  await page.getByTestId('login-dropdown-btn').click();
  await page.getByTestId('login-api-provider-btn').click();
  await page.getByTestId('login-with-idir').click();
  await page.waitForURL(issuer + '/protocol/openid-connect/auth?*');
  // Use only the disposable realm's local test account.
  expect(new URL(page.url()).origin).toBe(new URL(issuer).origin);
  await page.locator('#username').fill('janis@idir');
  await page.locator('#password').fill('awsummer');
  await page.locator('#kc-login').click();
  await expect(page.getByTestId('navbar-link-My Access')).toBeVisible({ timeout: 15000 });
  expect(new URL(page.url()).origin).toBe(new URL(portal).origin);
  const response = await page.request.get(new URL('/admin/session', portal).href);
  expect(response.status()).toBe(200);
  const access = response.headers()['x-auth-request-access-token'];
  const claims = JSON.parse(Buffer.from(access.split('.')[1], 'base64url'));
  expect(claims.iss).toBe(issuer);
  expect(claims.preferred_username).toBe('janis@idir');
});
