/** The Open Graph image of a page: words on ink at the left, the print beside them. */
export function SocialCard({ title, description, print }: { title: string; description?: string; print: string }) {
  const label = { fontFamily: 'IBM Plex Mono', fontSize: 20, letterSpacing: '0.12em', color: '#a6a6aa' };
  return (
    <div style={{ display: 'flex', width: '100%', height: '100%', backgroundColor: '#000000', color: '#f5f5f5', fontFamily: 'Archivo' }}>
      <div style={{ display: 'flex', flexDirection: 'column', width: 780, height: '100%', flexShrink: 0, padding: '56px 56px 56px 64px' }}>
        <svg width="63" height="55" viewBox="16 24 175 152">
          <path d="M17 25H167V55A272.5 272.5 0 0 0 17 100Z M17 175H167V145A272.5 272.5 0 0 1 17 100Z" fill="#f5f5f5" />
          <circle cx="154.93" cy="100" r="34.5" fill="#f5f5f5" />
          <path d="M165.97 78.61A44.2 44.2 0 0 1 165.97 121.39A44.2 44.2 0 0 1 165.97 78.61Z" fill="#000000" />
        </svg>
        <div style={{ ...label, marginTop: 'auto' }}>BEELZEBUB OSS · DOCUMENTATION</div>
        <div style={{ marginTop: 20, fontSize: 64, fontWeight: 700, lineHeight: 1.06, letterSpacing: '-0.01em', fontStretch: '112%' }}>{title}</div>
        <div style={{ marginTop: 24, fontSize: 30, lineHeight: 1.35, color: '#c9c9c5', lineClamp: 3 }}>{description}</div>
        <div style={{ ...label, marginTop: 40 }}>DOCS.BEELZEBUB.AI</div>
      </div>
      <img src={print} style={{ width: 420, height: 630, objectFit: 'none', objectPosition: '76% 30%' }} />
    </div>
  );
}
