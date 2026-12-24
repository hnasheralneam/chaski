interface Node { type: string; value?: string; children?: Node[] }

/** Turns the <br> that models write inside table cells into a line break. Any other HTML stays plain text. */
export function lineBreaks() {
  return (tree: Node) => {
    const visit = (node: Node) => {
      node.children?.forEach((child, i) => {
        if (child.type === 'html' && /^<br\s*\/?>$/i.test(child.value?.trim() ?? '')) node.children![i] = { type: 'break' };
        else visit(child);
      });
    };
    visit(tree);
  };
}
