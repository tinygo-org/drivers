package w5100

// Common registers, datasheet section 3.1.
const (
	regMode        = 0x0000
	regGatewayAddr = 0x0001
	regSubnetMask  = 0x0005
	regMAC         = 0x0009
	regIPAddr      = 0x000F
	regIntMask     = 0x0016
	regRetryTime   = 0x0017
	regRetryCount  = 0x0019
	regRXMemSize   = 0x001A
	regTXMemSize   = 0x001B
)

// Socket registers, datasheet section 3.2. Socket n is at 0x0400 + n*0x0100.
const (
	sockMode           = 0x00
	sockCmd            = 0x01
	sockInt            = 0x02
	sockStatus         = 0x03
	sockSrcPort        = 0x04
	sockDestIP         = 0x0C
	sockDestPort       = 0x10
	sockTXFreeSize     = 0x20
	sockTXWritePtr     = 0x24
	sockRXReceivedSize = 0x26
	sockRXReadPtr      = 0x28
)

// Socket modes.
const (
	sockModeTCP = 0x01
	sockModeUDP = 0x02
)

// Socket commands.
const (
	sockCmdOpen       = 0x01
	sockCmdListen     = 0x02
	sockCmdConnect    = 0x04
	sockCmdDisconnect = 0x08
	sockCmdClose      = 0x10
	sockCmdSend       = 0x20
	sockCmdRecv       = 0x40
)

// Socket statuses.
const (
	sockStatusClosed      = 0x00
	sockStatusInit        = 0x13
	sockStatusListen      = 0x14
	sockStatusSynSent     = 0x15
	sockStatusSynRecv     = 0x16
	sockStatusEstablished = 0x17
	sockStatusFinWait     = 0x18
	sockStatusClosing     = 0x1A
	sockStatusTimeWait    = 0x1B
	sockStatusCloseWait   = 0x1C
	sockStatusLastAck     = 0x1D
	sockStatusUDP         = 0x22
)

// Socket interrupts.
const (
	sockIntConnect uint8 = 1 << iota
	sockIntDisconnect
	sockIntReceive
	sockIntTimeout
	sockIntSendOK
)

// Each socket gets 2 KB of the 8 KB TX and RX memory, datasheet section 4.1 (RMSR, TMSR).
const (
	numSockets  = 4
	sockBufSize = 2048
	sockBufMask = sockBufSize - 1
	memSize2K   = 0x55
	txBase      = 0x4000
	rxBase      = 0x6000
)

func sockReg(sockn uint8, reg uint16) uint16 {
	return 0x0400 + uint16(sockn)<<8 + reg
}
