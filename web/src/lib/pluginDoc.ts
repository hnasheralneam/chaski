import type { Scheme, Tokens } from '../theme/m3';

/** The same check as on the server, right where the policy is written: a scheme, a host, and maybe a port. */
const ORIGIN = /^(https?|wss?):\/\/[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$/;

/** The policy of a plugin's page. Scripts may connect only to the approved addresses. */
export function pluginPolicy(network: string[], extraOrigins: string[] = [], allowSandboxedFrames = false): string {
  const allowed = [...network, ...extraOrigins].filter((n) => ORIGIN.test(n));
  const connect = Array.from(new Set(allowed)).join(' ') || "'none'";
  const frameSrc = allowSandboxedFrames ? 'blob: data:' : "'none'";
  return `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; font-src data:; connect-src ${connect}; frame-src ${frameSrc}; form-action 'none'; base-uri 'none'`;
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
    '--action': c.accent,
    '--on-action': c.onAccent,
    '--secondary-container': c.secondaryContainer,
    '--on-secondary-container': c.onSecondaryContainer,
    '--error-container': c.errorContainer,
    '--on-error-container': c.onErrorContainer,
    '--warning': c.warning,
    '--error': c.error,
    '--border': c.outlineVariant,
    '--outline': c.outline,
  };
}

/** An M3 cookie shape and a check mark, for use as CSS masks. */
const COOKIE = `M${Array.from({ length: 144 }, (_, i) => {
  const a = (i / 144) * 2 * Math.PI, r = 48 * (0.945 + 0.055 * Math.cos(9 * a));
  return `${(50 + r * Math.sin(a)).toFixed(1)} ${(50 - r * Math.cos(a)).toFixed(1)}`;
}).join('L')}Z`;
const mask = (size: number, path: string) => `url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 ${size} ${size}'%3E%3Cpath d='${path}'/%3E%3C/svg%3E")`;

/** Only elements are styled, so that a page can override everything with its own classes. */
function baseCss(scheme: Scheme, c: Tokens): string {
  const vars = Object.entries(themeVars(c)).map(([k, v]) => `${k}:${v};`).join('');
  return `:root{color-scheme:${scheme};${vars}--shape-cookie:${mask(100, COOKIE)};--icon-check:${mask(24, 'M9 16.2 4.8 12l-1.4 1.4L9 19 21 7l-1.4-1.4z')};--spring:350ms cubic-bezier(.42,1.67,.21,.9);--fade:150ms cubic-bezier(.31,.94,.34,1);}
*{box-sizing:border-box;scrollbar-width:thin;scrollbar-color:var(--surface-highest) transparent;}
[hidden]{display:none!important;}
html,body{margin:0;height:100%;background:var(--bg);color:var(--fg);font-family:"Google Sans Flex","Roboto",system-ui,sans-serif;font-size:14px;line-height:1.5;}
body{padding:8px 24px 24px;}
h1,h2,h3{font-weight:650;line-height:1.25;font-variation-settings:"ROND" 100;}
button{font:inherit;font-weight:600;font-variation-settings:"ROND" 100;min-height:40px;padding:6px 20px;border:0;border-radius:20px;color:var(--fg);background:var(--surface-high);cursor:pointer;transition:border-radius var(--spring),background-color var(--fade),color var(--fade);}
button:hover{background:var(--surface-highest);}
button:active{border-radius:10px;}
button.primary{background:var(--action);color:var(--on-action);}
button.primary:hover{background:color-mix(in srgb,var(--action) 90%,var(--on-action));}
button:disabled{opacity:.45;cursor:default;}
input,textarea,select{font:inherit;color:var(--fg);background-color:transparent;border:1px solid var(--outline);border-radius:14px;padding:8px 14px;min-height:40px;}
:is(input,textarea)::placeholder{color:var(--muted);opacity:.85;}
select{appearance:none;padding-right:36px;background-image:linear-gradient(45deg,transparent 50%,var(--muted) 50%),linear-gradient(-45deg,transparent 50%,var(--muted) 50%);background-size:5px 5px;background-position:right 19px center,right 14px center;background-repeat:no-repeat;}
option{color:var(--fg);background:var(--surface-high);}
:focus-visible{outline:2px solid var(--primary);outline-offset:2px;}
:is(input,textarea,select):focus-visible{outline-offset:-2px;}
input[type="checkbox"]{appearance:none;flex-shrink:0;position:relative;width:18px;height:18px;min-height:0;margin:0;padding:0;border:2px solid var(--muted);border-radius:4px;cursor:pointer;transition:background-color var(--fade),border-color var(--fade);}
input[type="checkbox"]:checked{background:var(--accent);border-color:var(--accent);}
input[type="checkbox"]:checked::after{content:"";position:absolute;inset:-1px;background:var(--bg);-webkit-mask:var(--icon-check) center/contain no-repeat;mask:var(--icon-check) center/contain no-repeat;}
input[type="checkbox"]:focus-visible{outline-offset:2px;}
@media (prefers-reduced-motion:reduce){*,*::before,*::after{animation-duration:.01ms!important;transition-duration:.01ms!important;}}
a{color:var(--primary);}`;
}

/** The file that a page shows, as the page gets to know it. */
export interface PluginFile { name: string; path: string; version: string }

/** The chat that a page is open beside. args are those of the tool call that last opened it, and seq tells calls apart. */
export interface PluginPanel { session: string; args: Record<string, unknown>; seq: number }

const inScript = (v: unknown) => JSON.stringify(v).replace(/</g, '\\u003c');

const bridge = (frameId: string, network: string[], vncProxy = '', file: PluginFile | null = null, panel: PluginPanel | null = null) => `<script>(function(){
var frameId=${JSON.stringify(frameId)},seq=0,pending=Object.create(null),watchers=[],panelWatchers=[],activityWatchers=[];
function send(type,data){parent.postMessage(Object.assign({type:'chaski-plugin-'+type,frameId:frameId},data),'*');}
window.addEventListener('message',function(e){
  var d=e.data;if(e.source!==parent||!d||d.frameId!==frameId)return;
  if(d.type==='chaski-plugin-theme'){
    var r=document.documentElement;
    r.style.colorScheme=d.scheme;
    Object.keys(d.vars).forEach(function(k){r.style.setProperty(k,d.vars[k]);});
  }else if(d.type==='chaski-plugin-file'){
    window.chaski.file=d.file;watchers.forEach(function(w){w(d.file);});
  }else if(d.type==='chaski-plugin-panel'){
    if(window.chaski.panel&&window.chaski.panel.seq===d.panel.seq)return;
    window.chaski.panel=d.panel;panelWatchers.forEach(function(w){w(d.panel);});
  }else if(d.type==='chaski-plugin-activity'){
    activityWatchers.forEach(function(w){w();});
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
  file:${inScript(file)},
  panel:${inScript(panel)},
  onPanel:function(fn){panelWatchers.push(fn);},
  onActivity:function(fn){activityWatchers.push(fn);},
  onFile:function(fn){watchers.push(fn);},
  readFile:function(path){return request('read',path===undefined?{}:{path:String(path)});},
  ask:function(text){send('ask',{text:String(text||'')});},
  network:${JSON.stringify(network.filter((n) => ORIGIN.test(n)))},
  vncProxy:${JSON.stringify(vncProxy)},
  call:function(action,args){
    return request('call',{action:String(action),args:args===undefined?{}:args});
  },
  openChat:function(prompt,title){send('chat',{prompt:String(prompt||''),title:title?String(title):''});},
  draft:function(text){send('draft',{text:String(text||'')});},
  toast:function(message){send('toast',{message:String(message||'')});},
  reload:function(){send('reload');}
};
})();</script>`;

/**
 * The document of a plugin's frame. The policy, theme, and bridge come before everything the plugin wrote, so nothing
 * in it can run ahead of them. The parser merges a later <html>, <head>, or <body> tag into the document.
 */
export function pluginDoc(html: string, frameId: string, scheme: Scheme, colors: Tokens, network: string[] = [], vncProxy = '', file: PluginFile | null = null, fonts = '', panel: PluginPanel | null = null, allowSandboxedFrames = false): string {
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
  return `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${pluginPolicy(network, extraOrigins, allowSandboxedFrames)}"><style>${fonts}${baseCss(scheme, colors)}</style>${bridge(frameId, network, vncProxy, file, panel)}${html}`;
}
