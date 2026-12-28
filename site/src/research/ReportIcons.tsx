export function CalendarIcon() {
  return (
    <svg aria-hidden="true" width="22" height="22" viewBox="0 0 16 16" fill="currentColor" shapeRendering="crispEdges">
      <path d="M3 0h3v2h4V0h3v2h2v1h1v12h-1v1H1v-1H0V3h1V2h2z" />
      <path fill="#ff696c" d="M1 3h2v2h3V3h4v2h3V3h2v3H1z" />
      <path fill="#a1dfff" d="M1 7h14v8H1z" />
      <path fill="#fff" d="M1 7h13v7H1zM4 1h1v3H4zm7 0h1v3h-1z" />
      <path fill="#276ace" d="M3 8h2v2H3zm4 0h2v2H7zm4 0h2v2h-2zm-8 3h2v2H3zm4 0h2v2H7z" />
    </svg>
  );
}

export function citationIcon(copied: boolean) {
  return (
    <svg aria-hidden="true" width="20" height="20" viewBox="0 0 16 16" fill="currentColor" shapeRendering="crispEdges">
      {copied ? <path d="M1 7h3v2h2V7h2V5h2V3h2V1h3v4h-2v2h-2v2H9v2H7v2H5v-1H3v-2H1z" /> : (
        <>
          <path d="M1 0h9v1h1v3h4v1h1v10h-1v1H6v-1H5v-3H1v-1H0V1h1z" />
          <path fill="#60bcff" d="M1 1h9v3H6v1H5v6H1z" />
          <path fill="#a1dfff" d="M6 5h9v10H6z" />
          <path fill="#fff" d="M6 5h8v9H6z" />
          <path d="M8 7h5v1H8zm0 2h5v1H8zm0 2h3v1H8z" />
        </>
      )}
    </svg>
  );
}
