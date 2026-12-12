import type { NetKind } from '../../api/mounts'

type Form = { kind: NetKind; host: string; port: string; user: string; path: string }
const SCHEME: Record<string, NetKind> = { smb: 'smb', cifs: 'smb', nfs: 'nfs', sftp: 'sftp', ssh: 'sftp', ftp: 'ftp', dav: 'webdav', davs: 'webdav', webdav: 'webdav', webdavs: 'webdav' }
const decode = (s: string) => {
  try {
    return decodeURIComponent(s)
  } catch {
    return s
  }
}

/** Parse a whole pasted address (smb://, \\server\share, sftp://user@server:port/dir, server:/path) and split it into fields */
export function readAddress<T extends Form>(f: T): T {
  const text = f.host.trim()
  const fill = (kind: NetKind, host: string, path = '', user = '', port = ''): T => ({
    ...f,
    kind,
    host,
    path: path.replace(/\/+$/, '') || (kind === f.kind ? f.path : ''),
    user: user || f.user,
    port: port || (kind === f.kind ? f.port : ''),
  })

  if (/^https?:\/\//i.test(text)) return { ...f, host: text, kind: f.kind === 's3' ? 's3' : 'webdav', path: f.kind === 's3' || f.kind === 'webdav' ? f.path : '' }
  const unc = text.match(/^\\\\([^\\]+)\\?(.*)$/)
  if (unc) return fill('smb', unc[1], unc[2].replaceAll('\\', '/'))
  const url = text.match(/^([a-z]+):\/\/(?:([^@/]*)@)?([^/:]+)(?::(\d+))?(\/.*)?$/i)
  const kind = url && SCHEME[url[1].toLowerCase()]
  if (url && kind) {
    const path = decode(url[5] ?? '')
    if (kind === 'webdav')
      return {
        ...f,
        kind,
        host: `${/s$/i.test(url[1]) ? 'https' : 'http'}://${url[3]}${url[4] ? `:${url[4]}` : ''}${url[5] ?? ''}`,
        user: decode(url[2]?.split(':')[0] ?? '') || f.user,
        path: f.kind === kind ? f.path : '',
      }
    return fill(kind, url[3], kind === 'smb' ? path.replace(/^\/+/, '') : path, decode(url[2]?.split(':')[0] ?? ''), kind === 'ftp' || kind === 'sftp' ? url[4] : '')
  }
  // Without http: home addresses usually have no certificate
  if ((f.kind === 'webdav' || f.kind === 's3') && /^[^\s/:]+(:\d+)?(\/.*)?$/.test(text))
    return { ...f, host: `${/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)[\d.]+([:/]|$)/.test(text) ? 'http' : 'https'}://${text}` }
  const nfs = text.match(/^([^\s/:@]+):(\/(?!\/).*)$/)
  if (nfs && f.kind !== 'sftp' && f.kind !== 'ftp') return fill('nfs', nfs[1], nfs[2])
  if (f.kind === 'sftp' || f.kind === 'ftp') {
    const login = text.match(/^(?:([^\s@/:]+)@)?([^\s/:@]+)(?::(\d+))?(?::?(\/.*))?$/)
    if (login) return fill(f.kind, login[2], login[4], login[1], login[3])
  }
  if (f.kind === 'smb') {
    const [host, ...rest] = text.split(/[\\/]/)
    if (rest.length) return fill('smb', host, rest.join('/'))
  }
  return { ...f, host: text }
}
