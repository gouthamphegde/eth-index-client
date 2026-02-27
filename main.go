package main

import "fmt"

const (
	reset   = "\033[0m"
	bold    = "\033[1m"
	cyan    = "\033[36m"
	purple  = "\033[35m"
	yellow  = "\033[33m"
	white   = "\033[97m"
	dimGray = "\033[90m"
)

func printLogo() {
	ethDiamond := purple + `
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
` + reset

	title := cyan + bold + `
 ███████╗████████╗██╗  ██╗    ██╗███╗   ██╗██████╗ ███████╗██╗  ██╗███████╗██████╗
 ██╔════╝╚══██╔══╝██║  ██║    ██║████╗  ██║██╔══██╗██╔════╝╚██╗██╔╝██╔════╝██╔══██╗
 █████╗     ██║   ███████║    ██║██╔██╗ ██║██║  ██║█████╗   ╚███╔╝ █████╗  ██████╔╝
 ██╔══╝     ██║   ██╔══██║    ██║██║╚██╗██║██║  ██║██╔══╝   ██╔██╗ ██╔══╝  ██╔══██╗
 ███████╗   ██║   ██║  ██║    ██║██║ ╚████║██████╔╝███████╗██╔╝ ██╗███████╗██║  ██║
 ╚══════╝   ╚═╝   ╚═╝  ╚═╝    ╚═╝╚═╝  ╚═══╝╚═════╝ ╚══════╝╚═╝  ╚═╝╚══════╝╚═╝  ╚═╝
` + reset

	tagline := white + bold + "         ⟠  Real-time Ethereum Blockchain Indexer  ⟠" + reset
	divider := dimGray + "  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━" + reset
	version := yellow + "  v0.1.0" + reset + dimGray + "  |  github.com/gouthamphegde/eth-index-client" + reset

	fmt.Println(ethDiamond)
	fmt.Println(title)
	fmt.Println(tagline)
	fmt.Println(divider)
	fmt.Println(version)
	fmt.Println()
}

func main() {
	printLogo()
	fmt.Println(bold + cyan + "  ➜  Starting ETH Indexer..." + reset)
	fmt.Println()
}
