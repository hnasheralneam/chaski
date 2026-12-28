import type { Scheme, Tokens } from '../theme/m3';

/** The same check as on the server, right where the policy is written: a scheme, a host, and maybe a port. */
const ORIGIN = /^(https?|wss?):\/\/[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$/;

/** The policy of a plugin's page. Scripts may connect only to the approved addresses. */
export function pluginPolicy(network: string[], extraOrigins: string[] = []): string {
  const allowed = [...network, ...extraOrigins].filter((n) => ORIGIN.test(n));
  const connect = Array.from(new Set(allowed)).join(' ') || "'none'";
  return `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src ${connect}; frame-src 'none'; form-action 'none'; base-uri 'none'`;
}

export function themeVars(c: Tokens): Record<string, string> {
  return {
    '--bg': c.surface,
    '--canvas': c.canvas,
    '--surface': c.surfaceContainerLow,
    '--surface-high': c.surfaceContainerHigh,
    '--surface-highest': c.surfaceContainerHighest,
    '--fg': c.onSurface,
    '--muted': c.onSurfaceVariant,
    '--primary': c.primary,
    '--on-primary': c.onPrimary,
    '--primary-container': c.primaryContainer,
    '--on-primary-container': c.onPrimaryContainer,
    '--accent': c.tertiary,
    '--error': c.error,
    '--border': c.outlineVariant,
    '--outline': c.outline,
  };
}

function baseCss(scheme: Scheme, c: Tokens): string {
  const vars = Object.entries(themeVars(c)).map(([k, v]) => `${k}:${v};`).join('');
  return `:root{color-scheme:${scheme};${vars}}
*{box-sizing:border-box;}
html,body{margin:0;height:100%;background:var(--bg);color:var(--fg);font-family:"Google Sans Flex","Roboto",system-ui,sans-serif;font-size:14px;line-height:1.5;}
body{padding:16px 20px;}
button{font:inherit;color:inherit;background:var(--surface-high);border:1px solid var(--border);border-radius:999px;padding:6px 14px;cursor:pointer;}
button.primary{background:var(--primary);color:var(--on-primary);border-color:transparent;}
button:hover{filter:brightness(1.06);}
button:disabled{opacity:.5;cursor:default;}
input,textarea,select{font:inherit;color:var(--fg);background:var(--surface);border:1px solid var(--border);border-radius:12px;padding:8px 12px;}
a{color:var(--primary);}`;
}

/** The file that a page shows, as the page gets to know it. */
export interface PluginFile { name: string; path: string; version: string }

const bridge = (frameId: string, network: string[], vncProxy = '', file: PluginFile | null = null) => `<script>(function(){
var frameId=${JSON.stringify(frameId)},seq=0,pending=Object.create(null),watchers=[];
function send(type,data){parent.postMessage(Object.assign({type:'chaski-plugin-'+type,frameId:frameId},data),'*');}
window.addEventListener('message',function(e){
  var d=e.data;if(e.source!==parent||!d||d.frameId!==frameId)return;
  if(d.type==='chaski-plugin-theme'){
    var r=document.documentElement;
    r.style.colorScheme=d.scheme;
    Object.keys(d.vars).forEach(function(k){r.style.setProperty(k,d.vars[k]);});
  }else if(d.type==='chaski-plugin-file'){
    window.chaski.file=d.file;watchers.forEach(function(w){w(d.file);});
  }else if(d.type==='chaski-plugin-result'&&pending[d.reqId]){
    var p=pending[d.reqId];delete pending[d.reqId];
    if(d.error!==undefined)p.reject(new Error(d.error));else p.resolve(d.result);
  }
});
document.addEventListener('click',function(e){
  var a=e.target.closest&&e.target.closest('a[href]'),url=a&&a.getAttribute('href');
  if(!e.defaultPrevented&&/^https?:/i.test(url||'')){e.preventDefault();send('link',{url:url});}
});
window.addEventListener('keydown',function(e){
  if((e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==='k'){e.preventDefault();send('palette');}
});
function request(type,data){
  return new Promise(function(resolve,reject){
    var reqId=++seq;pending[reqId]={resolve:resolve,reject:reject};
    send(type,Object.assign({reqId:reqId},data));
  });
}
window.chaski={
  file:${JSON.stringify(file).replace(/</g, '\\u003c')},
  onFile:function(fn){watchers.push(fn);},
  readFile:function(){return request('read',{});},
  ask:function(text){send('ask',{text:String(text||'')});},
  network:${JSON.stringify(network.filter((n) => ORIGIN.test(n)))},
  vncProxy:${JSON.stringify(vncProxy)},
  call:function(action,args){
    return request('call',{action:String(action),args:args===undefined?{}:args});
  },
  openChat:function(prompt,title){send('chat',{prompt:String(prompt||''),title:title?String(title):''});},
  toast:function(message){send('toast',{message:String(message||'')});},
  reload:function(){send('reload');}
};
})();</script>`;

/**
 * The document of a plugin's frame. The policy, theme, and bridge come before everything the plugin wrote, so nothing
 * in it can run ahead of them. The parser merges a later <html>, <head>, or <body> tag into the document.
 */
export function pluginDoc(html: string, frameId: string, scheme: Scheme, colors: Tokens, network: string[] = [], vncProxy = '', file: PluginFile | null = null): string {
  let extraOrigins: string[] = [];
  if (vncProxy) {
    try {
      const u = new URL(vncProxy);
      if ((u.protocol === 'ws:' || u.protocol === 'wss:') && ORIGIN.test(u.origin.toLowerCase())) {
        extraOrigins = [u.origin.toLowerCase()];
      } else {
        vncProxy = '';
      }
    } catch {
      vncProxy = '';
    }
  }
  return `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${pluginPolicy(network, extraOrigins)}"><style>${baseCss(scheme, colors)}</style>${bridge(frameId, network, vncProxy, file)}${html}`;
}
