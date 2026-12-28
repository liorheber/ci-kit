package rich

// Static pixel art from site/src/components/Icons.tsx. Keep report rendering
// independent of the website build and of any files in the target checkout.
var icons = map[string]string{
	"test-check": `<path d="M7 1h10v1h1v2h3v3h-1v1h-2v2h3v3h-1v1h-2v2h3v3h-1v1h-2v2h-1v1H7v-1H6v-2H4v-1H3v-3h3v-2H4v-1H3v-3h3V8H4V7H3V4h3V2h1z"/>
      <path fill="#5a719c" d="M7 2h10v20H7z"/>
      <path fill="#8ba5ce" d="M7 2h10v1H8v19H7z"/>
      <path d="M10 3h4v1h1v4h-1v1h-4V8H9V4h1zm0 6h4v1h1v4h-1v1h-4v-1H9v-4h1zm0 6h4v1h1v4h-1v1h-4v-1H9v-4h1z"/>
      <path fill="#ff4b41" d="M10 4h4v4h-4z"/>
      <path fill="#ffc83d" d="M10 10h4v4h-4z"/>
      <path fill="#2ce08a" d="M10 16h4v4h-4z"/>
      <path fill="white" d="M10 4h2v1h-1v1h-1zm0 6h2v1h-1v1h-1zm0 6h2v1h-1v1h-1z"/>`,
	"license": `<path d="M3 2h16v1h1v11h2v5h-2v4l-3-2-3 2v-3H3v-1H2V3h1z" />
      <path fill="#ffc65a" d="M3 3h16v16H3z" />
      <path fill="#fff6d1" d="M4 4h14v13H4z" />
      <path fill="#9f523a" d="M6 6h10v2H6zm0 4h7v1H6zm0 3h5v1H6z" />
      <path d="M14 11h6v1h1v1h1v5h-1v1h-2v1h-4v-1h-2v-1h-1v-5h1v-1h1z" />
      <path fill="#ed5d4b" d="M15 12h4v1h1v1h1v3h-1v1h-1v1h-4v-1h-1v-1h-1v-3h1v-1h1z" />
      <path fill="#ffbbb2" d="M15 13h3v1h-2v1h-2v-1h1z" />`,
	"pr-brief": `<path d="M5 2h15v1h1v1h1v5h-5v11h-1v1h-1v1H2v-1H1v-5h3V4h1z"/>
      <path fill="#ff994c" d="M17 4h1V3h2v1h1v4h-4zM2 17h10v3h1v1H3v-1H2z"/>
      <path fill="#ffd283" d="M5 4h1V3h11v1h-1v16h-1v1h-1v-1h-1v-4H5z"/>
      <path fill="#fff2b7" d="M6 4h9v12H6z"/>
      <path fill="#a34b33" d="M7 6h7v1H7zm0 3h7v1H7zm0 3h5v1H7z"/>
      <path fill="#ffe196" d="M2 17h10v1H2z"/>`,
	"lint": `<path d="M10 1h4v1h3v1h3v1h2v9h-1v2h-1v2h-2v2h-2v1h-2v1h-1v1h-2v-1h-1v-1H8v-1H6v-2H4v-2H3v-2H2V4h2V3h3V2h3z"/>
      <path fill="#1bb579" d="M10 2h4v1h3v1h3v1h1v8h-1v2h-1v1h-2v2h-2v1h-2v1h-2v-1H9v-1H7v-2H5v-1H4v-2H3V5h1V4h3V3h3z"/>
      <path fill="#63e898" d="M10 2h4v1h3v1h3v5h-1v3h-2v2h-2v1h-2v1h-2v1H8v-1H5v-1H4v-2H3V5h1V4h3V3h3z"/>
      <path fill="#c2ffbc" d="M4 5h3V4h3V3h4v1h-3v1H8v1H5v5H4z"/>
      <path d="M7 10h2v1h1v1h1v-1h1v-1h1V9h1V8h1V7h2v3h-1v1h-1v1h-1v1h-1v1h-1v1h-2v-1H9v-1H8v-1H7z"/>`,
	"visual-diff": `<path d="M6 2h15v1h1v13h-1v1h-3v4h-1v1H2v-1H1V8h1V7h3V3h1z"/>
      <path fill="#7b98ff" d="M6 3h15v13h-3V8h-1V7H6z"/>
      <path fill="#ccdbff" d="M6 3h14v1H7v3H6z"/>
      <path fill="#fff" d="M2 8h15v13H2z"/>
      <path fill="#9aacd6" d="M2 20h15v1H2z"/>
      <path fill="#54caff" d="M3 9h13v10H3z"/>
      <path fill="#fff58d" d="M12 10h3v3h-3z"/>
      <path fill="#119376" d="M3 16h1v-1h1v-1h1v-1h1v-1h2v1h1v1h1v1h1v1h1v3H3z"/>
      <path fill="#b9f59c" d="M3 16h1v-1h1v-1h1v-1h1v-1h2v1H8v1H7v1H6v1H5v1H3z"/>
      <path fill="#63d751" d="M9 19v-2h2v-1h1v-1h2v-1h2v5z"/>`,
	"release": `<path d="M2 3h12v1h1v1h1v1h1v1h1v1h1v1h1v1h1v1h1v1h1v3h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-3v-1h-1v-1h-1v-1H9v-1H8v-1H7v-1H6v-1H5v-1H4v-1H3v-1H2z"/>
      <path fill="#f46b78" d="M3 4h11v1h1v1h1v1h1v1h1v1h1v1h1v1h1v1h1v3h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-3v-1h-1v-1h-1v-1H9v-1H8v-1H7v-1H6v-1H5v-1H4v-1H3z"/>
      <path fill="#ffabb2" d="M3 4h11v1h1v1h1v1h1v1h1v1h1v1h1v1h1v2h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-2v-1h-1v-1h-1v-1H9v-1H8v-1H7v-1H6v-1H5v-1H4v-1H3z"/>
      <path fill="#fff1dc" d="M3 4h10v1H4v6H3z"/>
      <path d="M6 6h3v1h1v3H9v1H6v-1H5V7h1z"/>
      <path fill="white" d="M6 7h3v3H6z"/>
      <path fill="#ad2d4c" d="M14 10h2v2h2v2h-2v2h-2v-2h-2v-2h2z"/>`,
	"ci-doctor": `<path d="M8 2h8v1h1v3h4v1h1v1h1v11h-1v1h-1v1H3v-1H2v-1H1V8h1V7h1V6h4V3h1z"/>
      <path fill="#9883db" d="M8 3h8v3h-1V4H9v2H8z"/>
      <path fill="#8861d7" d="M3 7h18v1h1v11h-1v1H3v-1H2V8h1z"/>
      <path fill="#bd99ff" d="M3 7h17v1h1v9h-1v1H2V8h1z"/>
      <path fill="#edddff" d="M3 7h17v1H4v2H3z"/>
      <path fill="#774ac2" d="M3 13h18v1H3z"/>
      <path fill="white" d="M8 9h8v1h1v7h-1v1H8v-1H7v-7h1z"/>
      <path fill="#ab296a" d="M11 10h2v2h2v2h-2v2h-2v-2H9v-2h2z"/>`,
}
