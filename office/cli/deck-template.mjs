// The presentation that new decks start from: one theme, one master, and the layouts that slides are made with.
import { strToU8, zipSync } from 'fflate';

export const NS_A = 'http://schemas.openxmlformats.org/drawingml/2006/main';
export const NS_P = 'http://schemas.openxmlformats.org/presentationml/2006/main';
export const REL = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships';
export const PKG_REL = 'http://schemas.openxmlformats.org/package/2006/relationships';
export const HEAD = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n';
export const TYPE = 'application/vnd.openxmlformats-officedocument.presentationml';
export const THEME_TYPE = 'application/vnd.openxmlformats-officedocument.theme+xml';
export const ROOT = `xmlns:a="${NS_A}" xmlns:r="${REL}" xmlns:p="${NS_P}"`;
export const GROUP = '<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>';

const ACCENTS = ['3366E0', 'E0713A', '2A9D8F', '8E5BD0', 'D9A021', 'C2456B'];
const srgb = (name, v) => `<a:${name}><a:srgbClr val="${v}"/></a:${name}>`;
const fonts = (name) => `<a:latin typeface="${name}"/><a:ea typeface=""/><a:cs typeface=""/>`;
const line = (w) => `<a:ln w="${w}"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>`;

export const themeXml = () => `${HEAD}<a:theme xmlns:a="${NS_A}" name="Chaski"><a:themeElements><a:clrScheme name="Chaski">${srgb('dk1', '14171D')}${srgb('lt1', 'FFFFFF')}${srgb('dk2', '1A2540')}${srgb('lt2', 'EBF0FC')}${ACCENTS.map((c, i) => srgb(`accent${i + 1}`, c)).join('')}${srgb('hlink', ACCENTS[0])}${srgb('folHlink', ACCENTS[3])}</a:clrScheme><a:fontScheme name="Chaski"><a:majorFont>${fonts('Calibri')}</a:majorFont><a:minorFont>${fonts('Calibri')}</a:minorFont></a:fontScheme><a:fmtScheme name="Chaski"><a:fillStyleLst>${'<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>'.repeat(3)}</a:fillStyleLst><a:lnStyleLst>${line(6350)}${line(12700)}${line(19050)}</a:lnStyleLst><a:effectStyleLst>${'<a:effectStyle><a:effectLst/></a:effectStyle>'.repeat(3)}</a:effectStyleLst><a:bgFillStyleLst>${'<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>'.repeat(3)}</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`;

const fill = (c) => `<a:solidFill><a:schemeClr val="${c}"/></a:solidFill>`;
const background = (c) => `<p:bg><p:bgPr>${fill(c)}<a:effectLst/></p:bgPr></p:bg>`;
const holder = (id, name, ph, box, { body = '<a:bodyPr/>', style = '<a:lstStyle/>', text = name } = {}) => `<p:sp><p:nvSpPr><p:cNvPr id="${id}" name="${name}"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph ${ph}/></p:nvPr></p:nvSpPr><p:spPr>${box ? `<a:xfrm><a:off x="${box[0]}" y="${box[1]}"/><a:ext cx="${box[2]}" cy="${box[3]}"/></a:xfrm>` : ''}</p:spPr><p:txBody>${body}${style}${text === '#' ? '<a:p><a:fld id="{B6F15528-21DE-4FAA-801E-634DDDAF4B2B}" type="slidenum"><a:rPr/><a:t>‹#›</a:t></a:fld></a:p>' : `<a:p><a:r><a:rPr/><a:t>${text}</a:t></a:r></a:p>`}</p:txBody></p:sp>`;
const first = (size, color, bold = false) => `<a:lstStyle><a:lvl1pPr marL="0" indent="0" algn="l"><a:buNone/><a:defRPr sz="${size}"${bold ? ' b="1"' : ''}>${fill(color)}</a:defRPr></a:lvl1pPr></a:lstStyle>`;

const X = 685800, W = 10820400, TOP = 1600200, TALL = 4526280, HALF = 5227320;
const number = (id) => holder(id, 'Slide Number', 'type="sldNum" sz="quarter" idx="12"', null, { text: '#' });
const title = holder(2, 'Title', 'type="title"', null);

const LAYOUTS = [
  { type: 'title', name: 'Title Slide', bg: 'accent1', shapes: holder(2, 'Title', 'type="ctrTitle"', [838200, 1463040, 10515600, 2103120], { body: '<a:bodyPr anchor="b"><a:normAutofit/></a:bodyPr>', style: first(5400, 'lt1', true) }) + holder(3, 'Subtitle', 'type="subTitle" idx="1"', [838200, 3749040, 10515600, 1188720], { style: first(2400, 'lt1') }) },
  { type: 'secHead', name: 'Section Header', bg: 'bg2', shapes: `<p:sp><p:nvSpPr><p:cNvPr id="5" name="Edge"/><p:cNvSpPr/><p:nvPr userDrawn="1"/></p:nvSpPr><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="304800" cy="6858000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom>${fill('accent1')}<a:ln><a:noFill/></a:ln></p:spPr></p:sp>${holder(2, 'Title', 'type="title"', [838200, 1828800, 10515600, 1737360], { body: '<a:bodyPr anchor="b"><a:normAutofit/></a:bodyPr>', style: first(4400, 'tx1', true) })}${holder(3, 'Text', 'type="body" idx="1"', [838200, 3749040, 10515600, 1188720], { style: first(2200, 'tx1') })}` },
  { type: 'obj', name: 'Title and Content', shapes: title + holder(3, 'Content', 'idx="1"', null) + number(4) },
  { type: 'twoObj', name: 'Two Content', shapes: title + holder(3, 'Content Left', 'sz="half" idx="1"', [X, TOP, HALF, TALL]) + holder(4, 'Content Right', 'sz="half" idx="2"', [X + W - HALF, TOP, HALF, TALL]) + number(5) },
  { type: 'titleOnly', name: 'Title Only', shapes: title + number(3) },
  { type: 'blank', name: 'Blank', shapes: number(2) },
];

const level = (n, size, marL, indent, sign) => `<a:lvl${n}pPr marL="${marL}" indent="${-indent}" algn="l" defTabSz="914400" rtl="0" eaLnBrk="1" latinLnBrk="0" hangingPunct="1"><a:lnSpc><a:spcPct val="100000"/></a:lnSpc><a:spcBef><a:spcPts val="${n === 1 ? 1000 : 500}"/></a:spcBef>${sign ? `<a:buClr><a:schemeClr val="accent1"/></a:buClr><a:buFont typeface="Arial"/><a:buChar char="${sign}"/>` : '<a:buNone/>'}<a:defRPr sz="${size}" kern="1200">${fill('tx1')}<a:latin typeface="+mn-lt"/><a:ea typeface="+mn-ea"/><a:cs typeface="+mn-cs"/></a:defRPr></a:lvl${n}pPr>`;

const master = () => `${HEAD}<p:sldMaster ${ROOT}><p:cSld>${background('bg1')}<p:spTree>${GROUP}${holder(2, 'Title', 'type="title"', [X, 457200, W, 960120], { body: '<a:bodyPr vert="horz" lIns="91440" tIns="45720" rIns="91440" bIns="45720" rtlCol="0" anchor="ctr"><a:normAutofit/></a:bodyPr>' })}${holder(3, 'Text', 'type="body" idx="1"', [X, TOP, W, TALL], { body: '<a:bodyPr vert="horz" lIns="91440" tIns="45720" rIns="91440" bIns="45720" rtlCol="0"><a:normAutofit/></a:bodyPr>' })}${holder(4, 'Slide Number', 'type="sldNum" sz="quarter" idx="4"', [X + W - 1371600, 6309360, 1371600, 320040], { body: '<a:bodyPr anchor="ctr"/>', style: '<a:lstStyle><a:lvl1pPr algn="r"><a:defRPr sz="1200"><a:solidFill><a:schemeClr val="tx1"><a:lumMod val="65000"/><a:lumOff val="35000"/></a:schemeClr></a:solidFill></a:defRPr></a:lvl1pPr></a:lstStyle>', text: '#' })}</p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst>${LAYOUTS.map((_, i) => `<p:sldLayoutId id="${2147483649 + i}" r:id="rId${i + 1}"/>`).join('')}</p:sldLayoutIdLst><p:txStyles><p:titleStyle><a:lvl1pPr algn="l" defTabSz="914400" rtl="0" eaLnBrk="1" latinLnBrk="0" hangingPunct="1"><a:lnSpc><a:spcPct val="90000"/></a:lnSpc><a:spcBef><a:spcPct val="0"/></a:spcBef><a:buNone/><a:defRPr sz="3400" b="1" kern="1200">${fill('tx1')}<a:latin typeface="+mj-lt"/><a:ea typeface="+mj-ea"/><a:cs typeface="+mj-cs"/></a:defRPr></a:lvl1pPr></p:titleStyle><p:bodyStyle>${level(1, 2200, 285750, 285750, '•')}${level(2, 1900, 628650, 257175, '–')}${level(3, 1700, 971550, 228600, '•')}${level(4, 1600, 1314450, 228600, '–')}</p:bodyStyle><p:otherStyle><a:lvl1pPr marL="0" algn="l" defTabSz="914400"><a:defRPr sz="1800" kern="1200">${fill('tx1')}<a:latin typeface="+mn-lt"/><a:ea typeface="+mn-ea"/><a:cs typeface="+mn-cs"/></a:defRPr></a:lvl1pPr></p:otherStyle></p:txStyles></p:sldMaster>`;

const rels = (...list) => `${HEAD}<Relationships xmlns="${PKG_REL}">${list.map(([type, target], i) => `<Relationship Id="rId${i + 1}" Type="${type.includes('/') ? type : `${REL}/${type}`}" Target="${target}"/>`).join('')}</Relationships>`;

export function newDeck() {
  const override = (path, type) => `<Override PartName="/${path}" ContentType="${type}"/>`;
  const files = {
    '[Content_Types].xml': `${HEAD}<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>${override('ppt/presentation.xml', `${TYPE}.presentation.main+xml`)}${override('ppt/slideMasters/slideMaster1.xml', `${TYPE}.slideMaster+xml`)}${LAYOUTS.map((_, i) => override(`ppt/slideLayouts/slideLayout${i + 1}.xml`, `${TYPE}.slideLayout+xml`)).join('')}${override('ppt/theme/theme1.xml', THEME_TYPE)}${override('docProps/core.xml', 'application/vnd.openxmlformats-package.core-properties+xml')}</Types>`,
    '_rels/.rels': rels(['officeDocument', 'ppt/presentation.xml'], ['http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties', 'docProps/core.xml']),
    'docProps/core.xml': `${HEAD}<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><dcterms:created xsi:type="dcterms:W3CDTF">${new Date().toISOString().replace(/\.\d+/, '')}</dcterms:created></cp:coreProperties>`,
    'ppt/presentation.xml': `${HEAD}<p:presentation ${ROOT} saveSubsetFonts="1"><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst/><p:sldSz cx="12192000" cy="6858000"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`,
    'ppt/_rels/presentation.xml.rels': rels(['slideMaster', 'slideMasters/slideMaster1.xml'], ['theme', 'theme/theme1.xml']),
    'ppt/theme/theme1.xml': themeXml(),
    'ppt/slideMasters/slideMaster1.xml': master(),
    'ppt/slideMasters/_rels/slideMaster1.xml.rels': rels(...LAYOUTS.map((_, i) => ['slideLayout', `../slideLayouts/slideLayout${i + 1}.xml`]), ['theme', '../theme/theme1.xml']),
  };
  LAYOUTS.forEach((l, i) => {
    files[`ppt/slideLayouts/slideLayout${i + 1}.xml`] = `${HEAD}<p:sldLayout ${ROOT} type="${l.type}" preserve="1"><p:cSld name="${l.name}">${l.bg ? background(l.bg) : ''}<p:spTree>${GROUP}${l.shapes}</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`;
    files[`ppt/slideLayouts/_rels/slideLayout${i + 1}.xml.rels`] = rels(['slideMaster', '../slideMasters/slideMaster1.xml']);
  });
  return zipSync(Object.fromEntries(Object.entries(files).map(([k, v]) => [k, strToU8(v)])));
}

/** Notes pages need a master of their own. */
export const notesMaster = () => `${HEAD}<p:notesMaster ${ROOT}><p:cSld>${background('bg1')}<p:spTree>${GROUP}<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg" idx="2"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="685800" y="1143000"/><a:ext cx="5486400" cy="3086100"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr></p:sp>${holder(3, 'Notes', 'type="body" sz="quarter" idx="3"', [685800, 4400550, 5486400, 3600450])}</p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/><p:notesStyle><a:lvl1pPr marL="0" algn="l"><a:defRPr sz="1200">${fill('tx1')}<a:latin typeface="+mn-lt"/><a:ea typeface="+mn-ea"/><a:cs typeface="+mn-cs"/></a:defRPr></a:lvl1pPr></p:notesStyle></p:notesMaster>`;
export const notesSlide = (paragraphs) => `${HEAD}<p:notes ${ROOT}><p:cSld><p:spTree>${GROUP}<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr><p:spPr/></p:sp><p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/>${paragraphs}</p:txBody></p:sp></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:notes>`;
