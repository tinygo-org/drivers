package rc522

const (
	// PCD commands, MFRC522 datasheet section 10.3
	pcdIdle             = 0b00000000 // no action, cancels current command execution
	pcdMem              = 0b00000001 // stores 25 bytes into the internal buffer
	pcdGenerateRandomID = 0b00000010 // generates a 10-byte random ID number
	pcdCalcCRC          = 0b00000011 // activates the CRC coprocessor or performs a self test
	pcdTransmit         = 0b00000100 // transmits data from the FIFO buffer
	pcdNoChange         = 0b00000111 // no command change
	pcdReceive          = 0b00001000 // activates the receiver circuits
	pcdTransceive       = 0b00001100 // transmits the FIFO, then receives
	pcdMFAuthent        = 0b00001110 // performs the MIFARE standard authentication as a reader
	pcdSoftReset        = 0b00001111 // resets the MFRC522

	// PICC commands, ISO/IEC 14443-3 and MF1S50YYX datasheet
	piccREQA    = 0x26 // wakes cards in IDLE, 7 bit frame
	piccWUPA    = 0x52 // wakes cards in IDLE or HALT, 7 bit frame
	piccCT      = 0x88 // cascade tag, marks an incomplete UID
	piccSEL_CL1 = 0x93 // anticollision and select, cascade level 1
	piccSEL_CL2 = 0x95 // anticollision and select, cascade level 2
	piccSEL_CL3 = 0x97 // anticollision and select, cascade level 3
	piccHALT    = 0x50 // puts an active card into HALT
	piccRATS    = 0xE0 // request for answer to select

	piccMF_AUTH_KEY_A = 0x60 // authenticate with key A
	piccMF_AUTH_KEY_B = 0x61 // authenticate with key B
	piccMF_READ       = 0x30 // reads one 16 byte block
	piccMF_WRITE      = 0xA0 // writes one 16 byte block
	piccMF_DECREMENT  = 0xC0 // decrements a value block into the transfer buffer
	piccMF_INCREMENT  = 0xC1 // increments a value block into the transfer buffer
	piccMF_RESTORE    = 0xC2 // copies a value block into the transfer buffer
	piccMF_TRANSFER   = 0xB0 // writes the transfer buffer to a block

	// MIFARE Ultralight, MF0ICU1 datasheet section 8.6.
	piccUL_WRITE = 0xA2 // writes one 4 byte page

	mfACK = 0xA // 4 bit ACK from a MIFARE Classic card
)

// AuthMode selects MIFARE Classic authentication with Key A or Key B.
type AuthMode uint8

const (
	AuthKeyA AuthMode = piccMF_AUTH_KEY_A
	AuthKeyB AuthMode = piccMF_AUTH_KEY_B
)
