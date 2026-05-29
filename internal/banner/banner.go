// Package banner renders the startup banner for the indexer binary.
package banner

import (
	"fmt"
	"io"
)

const (
	reset   = "\033[0m"
	bold    = "\033[1m"
	cyan    = "\033[36m"
	purple  = "\033[35m"
	yellow  = "\033[33m"
	white   = "\033[97m"
	dimGray = "\033[90m"
)

const ethDiamond = `
        /\
       /  \
      / /\ \
     / /  \ \
    / /    \ \
   / / ETH  \ \
  / /________\ \
  \ \        / /
   \ \      / /
    \ \    / /
     \ \  / /
      \ \/ /
       \  /
        \/
`

const title = `
 ███████╗████████╗██╗  ██╗    ██╗███╗   ██╗██████╗ ███████╗██╗  ██╗███████╗██████╗
 ██╔════╝╚══██╔══╝██║  ██║    ██║████╗  ██║██╔══██╗██╔════╝╚██╗██╔╝██╔════╝██╔══██╗
 █████╗     ██║   ███████║    ██║██╔██╗ ██║██║  ██║█████╗   ╚███╔╝ █████╗  ██████╔╝
 ██╔══╝     ██║   ██╔══██║    ██║██║╚██╗██║██║  ██║██╔══╝   ██╔██╗ ██╔══╝  ██╔══██╗
 ███████╗   ██║   ██║  ██║    ██║██║ ╚████║██████╔╝███████╗██╔╝ ██╗███████╗██║  ██║
 ╚══════╝   ╚═╝   ╚═╝  ╚═╝    ╚═╝╚═╝  ╚═══╝╚═════╝ ╚══════╝╚═╝  ╚═╝╚══════╝╚═╝  ╚═╝
`

// Print writes the banner to w. Version is printed in the footer line.
func Print(w io.Writer, version string) {
	fmt.Fprint(w, purple, ethDiamond, reset)
	fmt.Fprint(w, cyan, bold, title, reset)
	fmt.Fprintln(w, white+bold+"         ⟠  Real-time Ethereum Blockchain Indexer  ⟠"+reset)
	fmt.Fprintln(w, dimGray+"  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"+reset)
	fmt.Fprintln(w, yellow+"  "+version+reset+dimGray+"  |  github.com/gouthamphegde/eth-index-client"+reset)
	fmt.Fprintln(w)
}
