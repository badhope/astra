const fs = require('fs');
const os = require('os');
const path = require('path');
const { notarize } = require('@electron/notarize');

function resolveApiKeyPath(raw) {
  const value = String(raw || '').trim();
  if (!value) return '';
  if (fs.existsSync(value)) return value;
  let content = value;
  if (!value.includes('BEGIN PRIVATE KEY')) {
    try {
      const decoded = Buffer.from(value, 'base64').toString('utf8');
      if (decoded.includes('BEGIN PRIVATE KEY')) content = decoded;
    } catch {
      // keep original content; notarize will surface a clear credential error
    }
  }
  const keyPath = path.join(os.tmpdir(), `astra-apple-api-key-${process.pid}.p8`);
  fs.writeFileSync(keyPath, content, { mode: 0o600 });
  return keyPath;
}

/**
 * macOS notarization hook.
 * Signed builds are notarized only when Apple credentials are configured;
 * unsigned local builds (or forks without credentials) still produce artifacts.
 */
exports.default = async function notarizeHook(context) {
  const { electronPlatformName, appOutDir, packager } = context;
  if (electronPlatformName !== 'darwin') return;

  const hasApiKey = Boolean(
    process.env.APPLE_API_KEY && process.env.APPLE_API_KEY_ID && process.env.APPLE_API_ISSUER
  );
  const hasAppleId = Boolean(
    process.env.APPLE_ID && process.env.APPLE_APP_SPECIFIC_PASSWORD && process.env.APPLE_TEAM_ID
  );
  if (!hasApiKey && !hasAppleId) {
    console.log('[notarize] skipped: APPLE_ID/APPLE_API_KEY credentials are not configured');
    return;
  }

  const appPath = `${appOutDir}/${packager.appInfo.productFilename}.app`;
  if (hasApiKey) {
    const appleApiKey = resolveApiKeyPath(process.env.APPLE_API_KEY);
    await notarize({
      appPath,
      appleApiKey,
      appleApiKeyId: process.env.APPLE_API_KEY_ID,
      appleApiIssuer: process.env.APPLE_API_ISSUER,
    });
  } else {
    await notarize({
      appPath,
      appleId: process.env.APPLE_ID,
      appleIdPassword: process.env.APPLE_APP_SPECIFIC_PASSWORD,
      teamId: process.env.APPLE_TEAM_ID,
    });
  }
  console.log(`[notarize] submitted ${appPath}`);
};
