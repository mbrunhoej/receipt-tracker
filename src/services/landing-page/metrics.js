// Counts the requests nginx serves and publishes them for Prometheus. It runs inside nginx (njs) and
// is not part of the web app. njs knows only part of the language: no for...of and no spread, for example. nginx can only report its connections by itself.
//
// The counts are in the shared memory zone "metrics", because each worker process runs this apart.
// Label values come from the fixed lists here, never from what a client sends.

const PAGES = ['/', '/home', '/login', '/register']
// The codes that can come before a page, as in /da/home. src/i18n/index.ts has the same.
const LANGUAGES = ['en', 'da']
const METHODS = ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS']
const ASSET_TYPES = ['js', 'css', 'woff2', 'svg']
const CONNECTION_STATES = ['active', 'reading', 'writing', 'waiting']
const BUCKETS = [0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 30]

const HELP = {
  http_requests_total: ['counter', 'Requests answered. The route other is a path the app does not have, for which it is served too.'],
  http_response_body_bytes_total: ['counter', 'Bytes of response bodies that were sent.'],
  http_request_duration_seconds: ['histogram', 'Time from the first byte of the request to the last of the response.'],
  landing_page_app_loads_total: ['counter', 'Times the page of the app was served: full, or not_modified if the browser had it already.'],
  landing_page_asset_requests_total: ['counter', 'Requests for files of the app: full, not_modified or missing. A browser that asks for a missing one has an old version of the app open.'],
}

function labels(values) {
  return '{' + Object.keys(values).map((name) => `${name}="${values[name]}"`).join(',') + '}'
}

function add(series, amount) {
  ngx.shared.metrics.incr(series, amount, 0)
}

// A page is one route in every language.
function routeOf(path) {
  if (path.startsWith('/assets/')) return '/assets/'
  const parts = path.split('/')
  const page = LANGUAGES.includes(parts[1]) ? '/' + parts.slice(2).join('/') : path
  return PAGES.includes(page) ? page : 'other'
}

// The log of a request asks for this value, so it runs once, after the response has been sent.
function record(r) {
  try {
    count(r.variables)
  } catch (error) {
    r.error(`Counting a request failed: ${error}`)
  }
  return '1'
}

function count(request) {
  const path = (request.request_uri || '').split('?')[0]
  const method = METHODS.includes(request.request_method) ? request.request_method : 'other'
  const route = routeOf(path)
  const code = request.status
  const seconds = Number(request.request_time)

  add('http_requests_total' + labels({ method, route, code }), 1)
  add('http_response_body_bytes_total' + labels({ route }), Number(request.body_bytes_sent))
  BUCKETS.forEach((le) => {
    add('http_request_duration_seconds_bucket' + labels({ route, le }), seconds <= le ? 1 : 0)
  })
  add('http_request_duration_seconds_bucket' + labels({ route, le: '+Inf' }), 1)
  add('http_request_duration_seconds_sum' + labels({ route }), seconds)
  add('http_request_duration_seconds_count' + labels({ route }), 1)

  const result = { 200: 'full', 206: 'full', 304: 'not_modified', 404: 'missing' }[code]
  if (method !== 'GET' || !result) return
  if (route === '/assets/') {
    const extension = path.split('.').pop()
    const type = ASSET_TYPES.includes(extension) ? extension : 'other'
    add('landing_page_asset_requests_total' + labels({ type, result }), 1)
  } else if (result !== 'missing') {
    add('landing_page_app_loads_total' + labels({ result }), 1)
  }
}

// le is compared as a number, because the text format wants the buckets in order.
function sortKey(series) {
  const le = series.match(/,le="([^"]+)"/)
  if (!le) return [series, 0]
  return [series.replace(le[0], ''), le[1] === '+Inf' ? Infinity : Number(le[1])]
}

function compare(a, b) {
  if (a.key[0] !== b.key[0]) return a.key[0] < b.key[0] ? -1 : 1
  return a.key[1] - b.key[1]
}

function show(r) {
  const families = {}
  ngx.shared.metrics.items().forEach((item) => {
    const name = item[0].slice(0, item[0].indexOf('{')).replace(/_(bucket|sum|count)$/, '')
    if (!families[name]) families[name] = []
    families[name].push({ key: sortKey(item[0]), line: `${item[0]} ${item[1]}` })
  })
  let lines = []
  Object.keys(HELP).forEach((name) => {
    lines.push(`# HELP ${name} ${HELP[name][1]}`, `# TYPE ${name} ${HELP[name][0]}`)
    lines = lines.concat((families[name] || []).sort(compare).map((series) => series.line))
  })
  const variables = r.variables
  lines.push('# HELP nginx_connections Open connections by state. active includes the other three.')
  lines.push('# TYPE nginx_connections gauge')
  CONNECTION_STATES.forEach((state) => {
    lines.push(`nginx_connections{state="${state}"} ${variables['connections_' + state]}`)
  })
  lines.push('# HELP nginx_info The version of nginx.', '# TYPE nginx_info gauge')
  lines.push(`nginx_info{version="${variables.nginx_version}"} 1`)

  r.headersOut['Content-Type'] = 'text/plain; version=0.0.4; charset=utf-8'
  r.return(200, lines.join('\n') + '\n')
}

export default { record, show }
