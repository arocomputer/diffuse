package engine

import _ "embed"

// Instructions is the product's review judgment, the system prompt of every reviewer
// that reports through the review tools: what to report, how to work, and how to
// finish. It lives in src/engine/diffuse-instructions.md; the output contract is not
// here but in the tool descriptions.
//
//go:embed diffuse-instructions.md
var Instructions string
