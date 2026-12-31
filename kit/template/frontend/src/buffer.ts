// algokit-utils uses the Buffer of Node.js, which a browser does not have. This
// must be the first import of the page.
import { Buffer } from 'node:buffer'

globalThis.Buffer ??= Buffer
