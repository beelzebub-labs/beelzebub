/** Code in ink, with comments in gray and strings and values in the violet of the brand. */
function theme(name: string, type: 'light' | 'dark', ink: string, paper: string, gray: string, violet: string) {
  return {
    name,
    type,
    colors: { 'editor.foreground': ink, 'editor.background': paper },
    settings: [
      { settings: { foreground: ink, background: paper } },
      { scope: ['comment', 'punctuation.definition.comment'], settings: { foreground: gray } },
      { scope: ['string', 'constant', 'punctuation.definition.string'], settings: { foreground: violet } },
      // In a shell every argument counts as a string.
      { scope: ['string.unquoted.argument.shell', 'constant.other.option'], settings: { foreground: ink } },
      { scope: ['keyword', 'storage', 'entity.name.tag', 'entity.name.function', 'support.type.property-name'], settings: { fontStyle: 'bold' } },
    ],
  };
}

export const codeThemes = {
  light: theme('beelzebub-light', 'light', '#000000', '#f5f5f5', '#5a5a60', '#5b21d9'),
  dark: theme('beelzebub-dark', 'dark', '#f5f5f5', '#000000', '#a6a6aa', '#b29cff'),
};
