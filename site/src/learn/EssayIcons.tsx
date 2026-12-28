const check = <path d="M1 7h3v2h2V7h2V5h2V3h2V1h3v4h-2v2h-2v2H9v2H7v2H5v-1H3v-2H1z" />;

export function linkIcon(copied: boolean) {
  return (
    <svg aria-hidden="true" width="20" height="20" viewBox="0 0 16 16" fill="currentColor" shapeRendering="crispEdges">
      {copied ? check : (
        <>
          <path d="M9 0h5v1h1v1h1v5h-1v1h-1v1h-4V8H8V6H7V2h1V1h1zM2 7h4v1h2v2h1v4H8v1H7v1H2v-1H1v-1H0V9h1V8h1z" />
          <path fill="#60bcff" d="M9 1h5v1h1v5h-1v1h-4V6h3V3h-3v3H8V2h1zM2 8h4v2H3v3h3v-3h2v4H7v1H2v-1H1V9h1z" />
          <path d="M9 5h2v2h-1v1H9v1H8v1H7v1H5V9h1V8h1V7h1V6h1z" />
        </>
      )}
    </svg>
  );
}

export function articleIcon(copied: boolean) {
  return (
    <svg aria-hidden="true" width="20" height="20" viewBox="0 0 16 16" fill="currentColor" shapeRendering="crispEdges">
      {copied ? check : (
        <>
          <path d="M2 0h9v1h1v1h1v1h1v12h-1v1H2v-1H1V1h1z" />
          <path fill="#fff" d="M2 1h8v3h3v11H2z" />
          <path fill="#a1dfff" d="M11 2h1v1h-1zM3 2h6v4H3z" />
          <path d="M3 8h8v1H3zm0 2h8v1H3zm0 2h5v1H3z" />
        </>
      )}
    </svg>
  );
}
