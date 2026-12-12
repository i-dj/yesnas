const TOP_KEYS = new Set(['version', 'name', 'services', 'volumes', 'networks', 'configs', 'secrets'])

/** Common service properties: when they appear inside a service they always belong to the "service properties" level */
const SERVICE_KEYS = new Set([
  'image', 'container_name', 'ports', 'volumes', 'environment', 'env_file', 'restart', 'command', 'entrypoint', 'depends_on', 'networks', 'network_mode',
  'labels', 'healthcheck', 'user', 'working_dir', 'devices', 'cap_add', 'cap_drop', 'privileged', 'extra_hosts', 'hostname', 'logging', 'deploy',
  'shm_size', 'tmpfs', 'ulimits', 'security_opt', 'stop_grace_period', 'mem_limit', 'build', 'expose', 'platform', 'pull_policy', 'init', 'tty', 'stdin_open', 'runtime', 'group_add', 'sysctls',
])

/**
 * Format a Compose file: unify 2-space indent, remove tabs and trailing whitespace, merge extra blank lines, normalize `key: value` spacing.
 * Infer levels from the original indent, and use the Compose structure to fix common indent mistakes:
 * - unknown fields written at top level after services are moved back into services;
 * - service properties (image / restart ...) with wrong indent are moved to the property level;
 * - a line indented deeper under a "key: value" can't be its child, so treat it as a sibling.
 */
export function formatCompose(src: string) {
  const out: string[] = []
  const stack: number[] = [] // original indent of each level
  let inServices = false
  let svcIndent = -1 // original indent of the service name
  let propIndent = -1 // original indent of service properties
  let canNest = true // whether the previous line can have children (block field or list item)
  let lastKey = -1 // original indent of the previous block field
  let listAt = -1 // list items at the same indent as the parent field need one more indent level
  let comments: string[] = []
  let blank = false

  for (const raw of src.replace(/\t/g, '  ').split('\n')) {
    const line = raw.replace(/\s+$/, '')
    const t = line.trim()
    if (!t) {
      blank = out.length > 0
      continue
    }
    if (t.startsWith('#')) {
      comments.push(t)
      continue
    }
    const item = t.startsWith('- ') || t === '-'
    const key = item ? '' : (t.match(/^([\w.-]+)\s*:/)?.[1] ?? '')
    let ind = line.length - line.trimStart().length

    if (ind === 0 && (TOP_KEYS.has(key) || key.startsWith('x-'))) {
      inServices = key === 'services'
      svcIndent = propIndent = -1
      stack.length = 0
    } else if (inServices && stack.length >= 2 && SERVICE_KEYS.has(key)) {
      // service property: fixed at level 2
      if (propIndent < 0) propIndent = Math.max(ind, stack[1] + 1)
      stack.length = 2
      ind = propIndent
      canNest = true // the parent (service name) is always a block
    } else if (inServices && ind === 0) {
      ind = svcIndent > 0 ? svcIndent : 2 // unknown top-level field → service
    }

    while (stack.length && stack[stack.length - 1] > ind) stack.pop()
    const top = stack[stack.length - 1]
    if (!stack.length) stack.push(ind)
    else if (top < ind) {
      if (canNest) stack.push(ind)
      else stack[stack.length - 1] = ind // the previous line is a scalar, so it can only be a sibling
    }
    if (inServices && stack.length === 2 && svcIndent < 0) svcIndent = ind
    if (inServices && stack.length === 3 && propIndent < 0) propIndent = ind

    if (item && ind === lastKey) listAt = ind
    else if (!item && ind <= listAt) listAt = -1
    if (!item) lastKey = t.endsWith(':') ? ind : -1
    canNest = item || t.endsWith(':')
    const pad = '  '.repeat(stack.length - 1 + (item && ind === listAt ? 1 : 0))

    // one blank line between top-level fields; none before the first line of a block; at most one of the other blank lines
    const prev = out[out.length - 1]
    if (prev !== undefined && prev !== '' && !prev.endsWith(':') && (blank || stack.length === 1)) out.push('')
    blank = false
    for (const c of comments) out.push(pad + c)
    comments = []
    const body = item ? `- ${t.slice(1).trim()}`.trimEnd() : t.replace(/^([\w.-]+)\s*:\s*/, (_, k) => `${k}: `).trimEnd()
    out.push(pad + body)
  }
  for (const c of comments) out.push(c)
  return out.join('\n') + '\n'
}
