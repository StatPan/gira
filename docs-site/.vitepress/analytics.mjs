export const PROD_ORIGIN = 'https://gira.statpan.com'
export const BEACON_SCRIPT_URL = 'https://static.cloudflareinsights.com/beacon.min.js'
export const ANALYTICS_TOKEN_ENV = 'GIRA_DOCS_CF_WEB_ANALYTICS_TOKEN'
export const ANALYTICS_LOADER_ATTRIBUTE = 'data-gira-cf-web-analytics-loader'
export const ANALYTICS_BEACON_ATTRIBUTE = 'data-gira-cf-web-analytics-beacon'

const TOKEN_PATTERN = /^[A-Za-z0-9._-]+$/

export function resolveAnalyticsToken(env = process.env) {
  const raw = env?.[ANALYTICS_TOKEN_ENV]
  if (raw === undefined || raw === null) return null
  if (typeof raw !== 'string') {
    throw new Error(`${ANALYTICS_TOKEN_ENV} must be a string`)
  }
  const token = raw.trim()
  if (token === '') return null
  if (!TOKEN_PATTERN.test(token)) {
    throw new Error(`${ANALYTICS_TOKEN_ENV} contains invalid characters`)
  }
  return token
}

export function analyticsLoaderScript(token) {
  const beaconConfig = JSON.stringify({ token })
  return `(() => {
  const origin = ${JSON.stringify(PROD_ORIGIN)};
  const beaconUrl = ${JSON.stringify(BEACON_SCRIPT_URL)};
  if (window.location.origin !== origin) return;
  if (window.__giraCfWebAnalyticsLoaded) return;
  if (document.querySelector('script[${ANALYTICS_BEACON_ATTRIBUTE}]') ||
      document.querySelector('script[src="' + beaconUrl + '"]')) {
    window.__giraCfWebAnalyticsLoaded = true;
    return;
  }
  const beacon = document.createElement('script');
  beacon.setAttribute('type', 'module');
  beacon.setAttribute('src', beaconUrl);
  beacon.setAttribute('data-cf-beacon', ${JSON.stringify(beaconConfig)});
  beacon.setAttribute('${ANALYTICS_BEACON_ATTRIBUTE}', '');
  document.head.appendChild(beacon);
  window.__giraCfWebAnalyticsLoaded = true;
})();`
}

export function buildAnalyticsHead(env = process.env) {
  const token = resolveAnalyticsToken(env)
  if (!token) return []
  return [[
    'script',
    { [ANALYTICS_LOADER_ATTRIBUTE]: 'true' },
    analyticsLoaderScript(token)
  ]]
}
