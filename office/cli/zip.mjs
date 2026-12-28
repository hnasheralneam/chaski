// Reads and writes the zip packages that Office files are, leaving every part that is not touched as it was.
import { unzipSync, zipSync, strFromU8, strToU8 } from 'fflate';
import { DOMParser, XMLSerializer } from '@xmldom/xmldom';

const MAX_UNZIPPED = 400 << 20;

export class Package {
  constructor(bytes) {
    let total = 0;
    try {
      this.parts = unzipSync(bytes, {
        filter: (f) => {
          total += f.originalSize;
          if (total > MAX_UNZIPPED) throw new Error('the file is too large once unpacked');
          return true;
        },
      });
    } catch (e) {
      if (/too large/.test(e.message)) throw e;
      throw new Error('the file is damaged, protected with a password, or not an Office document');
    }
    this.docs = new Map();
  }

  has(path) { return path in this.parts; }

  /** The parsed XML of a part. Call touch() after changing it. */
  xml(path) {
    if (!this.docs.has(path)) {
      if (!this.has(path)) throw new Error(`the file has no ${path}`);
      this.docs.set(path, { doc: parse(strFromU8(this.parts[path])), changed: false });
    }
    return this.docs.get(path).doc;
  }

  touch(path) { this.docs.get(path).changed = true; }
  set(path, text) { this.parts[path] = strToU8(text); this.docs.delete(path); }
  remove(path) { delete this.parts[path]; this.docs.delete(path); }

  /** The parts that a part refers to, by relationship ID. */
  rels(path) {
    const at = relsPath(path);
    if (!this.has(at)) return new Map();
    const dir = path.slice(0, path.lastIndexOf('/') + 1);
    return new Map(els(this.xml(at), 'Relationship').map((r) => {
      const target = r.getAttribute('Target') ?? '';
      const external = r.getAttribute('TargetMode') === 'External';
      return [r.getAttribute('Id'), { type: (r.getAttribute('Type') ?? '').split('/').pop(), external, path: external ? target : resolve(dir, target) }];
    }));
  }

  bytes() {
    for (const [path, { doc, changed }] of this.docs) {
      if (changed) this.parts[path] = strToU8(new XMLSerializer().serializeToString(doc));
    }
    return zipSync(this.parts, { level: 6 });
  }
}

export const relsPath = (path) => path.replace(/([^/]*)$/, '_rels/$1.rels');

function resolve(dir, target) {
  if (target.startsWith('/')) return target.slice(1);
  const out = [];
  for (const s of (dir + target).split('/')) {
    if (s === '..') out.pop();
    else if (s !== '.') out.push(s);
  }
  return out.join('/');
}

export function parse(text) {
  if (/<!DOCTYPE/i.test(text)) throw new Error('the file holds a document type declaration, which Office files never have');
  return new DOMParser({ onError: (level, message) => { if (level !== 'warning') throw new Error(`damaged XML: ${message}`); } }).parseFromString(text.replace(/^\uFEFF/, ''), 'text/xml');
}

/** All elements below a node with a local name, in document order. */
export const els = (node, name) => Array.from(node.getElementsByTagNameNS('*', name));
export const kids = (node, name) => Array.from(node.childNodes).filter((n) => n.nodeType === 1 && (!name || n.localName === name));
export const kid = (node, name) => kids(node, name)[0];
export const text = (node) => node?.textContent ?? '';

/** A new element in the namespace, and with the prefix, of a sibling or parent. */
export function make(like, name, attrs = {}, body) {
  const prefix = like.prefix ? `${like.prefix}:` : '';
  const el = like.ownerDocument.createElementNS(like.namespaceURI, prefix + name);
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, String(v));
  if (body !== undefined) el.appendChild(like.ownerDocument.createTextNode(String(body)));
  return el;
}
