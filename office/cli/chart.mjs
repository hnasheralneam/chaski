// Charts for slides, each with the small workbook that PowerPoint opens to edit its data.
import * as XLSX from 'xlsx';
import { HEAD, NS_A, REL } from './deck-template.mjs';

export const CHART_TYPES = ['column', 'bar', 'line', 'pie'];
const NS_C = 'http://schemas.openxmlformats.org/drawingml/2006/chart';
const esc = (s) => String(s).replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/g, '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);

export function checkChart(c) {
  if (!CHART_TYPES.includes(c.type)) throw new Error(`chart type "${c.type}" is not known; use ${CHART_TYPES.join(', ')}`);
  if (!c.categories?.length || !c.series?.length) throw new Error('a chart needs categories and series');
  if (c.type === 'pie' && c.series.length > 1) throw new Error('a pie chart shows one series');
  for (const s of c.series) {
    if (s.values?.length !== c.categories.length) throw new Error(`the series "${s.name ?? ''}" has ${s.values?.length ?? 0} values for ${c.categories.length} categories`);
    if (s.values.some((v) => v !== null && !Number.isFinite(v))) throw new Error(`the values of the series "${s.name ?? ''}" have to be numbers, or null for a gap`);
  }
}

export function chartXml({ type, categories, series, format }) {
  const n = categories.length, pie = type === 'pie', line = type === 'line';
  const code = esc(format || (series.every((s) => s.values.every((v) => v === null || Number.isInteger(v))) ? '#,##0' : 'General'));
  const soft = '<a:solidFill><a:schemeClr val="tx1"><a:lumMod val="65000"/><a:lumOff val="35000"/></a:schemeClr></a:solidFill>';
  const type14 = (size, fill = soft) => `<c:txPr><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr sz="${size}">${fill}</a:defRPr></a:pPr><a:endParaRPr lang="en-US"/></a:p></c:txPr>`;
  const accent = (i) => `<a:solidFill><a:schemeClr val="accent${(i % 6) + 1}"/></a:solidFill>`;
  const labelled = pie || (series.length === 1 && n <= 12);
  const labels = (pos) => `<c:dLbls><c:numFmt formatCode="${pie ? '0%' : code}" sourceLinked="0"/><c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr>${type14(1400, '<a:solidFill><a:schemeClr val="tx1"/></a:solidFill>')}<c:dLblPos val="${pos}"/><c:showLegendKey val="0"/><c:showVal val="${pie ? 0 : 1}"/><c:showCatName val="0"/><c:showSerName val="0"/><c:showPercent val="${pie ? 1 : 0}"/><c:showBubbleSize val="0"/></c:dLbls>`;
  const column = (i) => XLSX.utils.encode_col(i + 1);
  const ser = series.map((s, i) => {
    const look = line ? `<c:spPr><a:ln w="34925" cap="rnd">${accent(i)}<a:round/></a:ln></c:spPr><c:marker><c:symbol val="circle"/><c:size val="7"/><c:spPr>${accent(i)}<a:ln><a:noFill/></a:ln></c:spPr></c:marker>`
      : pie ? categories.map((_, k) => `<c:dPt><c:idx val="${k}"/><c:bubble3D val="0"/><c:spPr>${accent(k)}<a:ln w="19050"><a:solidFill><a:schemeClr val="bg1"/></a:solidFill></a:ln></c:spPr></c:dPt>`).join('')
        : `<c:spPr>${accent(i)}</c:spPr><c:invertIfNegative val="0"/>`;
    return `<c:ser><c:idx val="${i}"/><c:order val="${i}"/><c:tx><c:strRef><c:f>Sheet1!$${column(i)}$1</c:f><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>${esc(s.name ?? '')}</c:v></c:pt></c:strCache></c:strRef></c:tx>${look}${labelled ? labels(line ? 't' : 'outEnd') : ''}<c:cat><c:strRef><c:f>Sheet1!$A$2:$A$${n + 1}</c:f><c:strCache><c:ptCount val="${n}"/>${categories.map((c, k) => `<c:pt idx="${k}"><c:v>${esc(c)}</c:v></c:pt>`).join('')}</c:strCache></c:strRef></c:cat><c:val><c:numRef><c:f>Sheet1!$${column(i)}$2:$${column(i)}$${n + 1}</c:f><c:numCache><c:formatCode>${code}</c:formatCode><c:ptCount val="${n}"/>${s.values.map((v, k) => (v === null ? '' : `<c:pt idx="${k}"><c:v>${v}</c:v></c:pt>`)).join('')}</c:numCache></c:numRef></c:val>${line ? '<c:smooth val="0"/>' : ''}</c:ser>`;
  }).join('');
  const bar = type === 'bar';
  const plot = pie ? `<c:pieChart><c:varyColors val="1"/>${ser}<c:firstSliceAng val="0"/></c:pieChart>`
    : `${line ? `<c:lineChart><c:grouping val="standard"/><c:varyColors val="0"/>${ser}<c:marker val="1"/>` : `<c:barChart><c:barDir val="${bar ? 'bar' : 'col'}"/><c:grouping val="clustered"/><c:varyColors val="0"/>${ser}<c:gapWidth val="60"/>`}<c:axId val="111111"/><c:axId val="222222"/></c:${line ? 'line' : 'bar'}Chart>`
      + `<c:catAx><c:axId val="111111"/><c:scaling><c:orientation val="${bar ? 'maxMin' : 'minMax'}"/></c:scaling><c:delete val="0"/><c:axPos val="${bar ? 'l' : 'b'}"/><c:numFmt formatCode="General" sourceLinked="0"/><c:majorTickMark val="none"/><c:minorTickMark val="none"/><c:tickLblPos val="low"/><c:spPr><a:ln w="9525">${soft}</a:ln></c:spPr>${type14(1400)}<c:crossAx val="222222"/><c:crosses val="autoZero"/><c:auto val="0"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/><c:noMultiLvlLbl val="0"/></c:catAx>`
      + `<c:valAx><c:axId val="222222"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="${labelled ? 1 : 0}"/><c:axPos val="${bar ? 'b' : 'l'}"/>${labelled ? '' : '<c:majorGridlines><c:spPr><a:ln w="6350"><a:solidFill><a:schemeClr val="tx1"><a:alpha val="18000"/></a:schemeClr></a:solidFill></a:ln></c:spPr></c:majorGridlines>'}<c:numFmt formatCode="${code}" sourceLinked="0"/><c:majorTickMark val="none"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/><c:spPr><a:ln><a:noFill/></a:ln></c:spPr>${type14(1200)}<c:crossAx val="111111"/><c:crosses val="${bar ? 'max' : 'autoZero'}"/><c:crossBetween val="between"/></c:valAx>`;
  const legend = pie || series.length > 1 ? `<c:legend><c:legendPos val="${pie ? 'b' : 't'}"/><c:overlay val="0"/>${type14(1400)}</c:legend>` : '';
  return `${HEAD}<c:chartSpace xmlns:c="${NS_C}" xmlns:a="${NS_A}" xmlns:r="${REL}"><c:date1904 val="0"/><c:roundedCorners val="0"/><c:chart><c:autoTitleDeleted val="1"/><c:plotArea><c:layout/>${plot}</c:plotArea>${legend}<c:plotVisOnly val="1"/><c:dispBlanksAs val="gap"/></c:chart><c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr><c:txPr><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr/></a:pPr><a:endParaRPr lang="en-US"/></a:p></c:txPr><c:externalData r:id="rId1"><c:autoUpdate val="0"/></c:externalData></c:chartSpace>`;
}

export function chartBook({ categories, series }) {
  const book = XLSX.utils.book_new();
  XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([['', ...series.map((s) => s.name ?? '')], ...categories.map((c, i) => [String(c), ...series.map((s) => s.values[i])])]), 'Sheet1');
  return new Uint8Array(XLSX.write(book, { type: 'array', bookType: 'xlsx', compression: true }));
}
