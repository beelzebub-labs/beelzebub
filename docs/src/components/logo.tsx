/** The Beelzebub mark. It takes the color of the text, and the pupil that of the page. */
export function Logo({ className }: { className?: string }) {
  return (
    <svg viewBox="16 24 175 152" className={className} aria-hidden="true">
      <path d="M17 25H167V55A272.5 272.5 0 0 0 17 100Z M17 175H167V145A272.5 272.5 0 0 1 17 100Z" fill="currentColor" />
      <circle cx="154.93" cy="100" r="34.5" fill="currentColor" />
      <path d="M165.97 78.61A44.2 44.2 0 0 1 165.97 121.39A44.2 44.2 0 0 1 165.97 78.61Z" fill="var(--color-fd-background)" />
    </svg>
  );
}
