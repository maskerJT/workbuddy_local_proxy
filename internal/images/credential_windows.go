package images

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	imageCredentialTarget   = "WorkBuddyLocalProxy/OpenAIImages"
	credTypeGeneric         = 1
	credPersistLocalMachine = 2    // Current user, persisted only on this machine.
	maxKeyUnits             = 1280 // CRED_MAX_CREDENTIAL_BLOB_SIZE (2560 bytes), UTF-16LE.
)

var (
	credentialDLL  = syscall.NewLazyDLL("advapi32.dll")
	credRead       = credentialDLL.NewProc("CredReadW")
	credWrite      = credentialDLL.NewProc("CredWriteW")
	credDelete     = credentialDLL.NewProc("CredDeleteW")
	credFree       = credentialDLL.NewProc("CredFree")
	setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")
)

// CREDENTIALW from wincred.h. Blob size is a byte count, excluding the NUL.
type imageWinCredential struct {
	flags, kind             uint32
	target, comment         *uint16
	lastWritten             syscall.Filetime
	blobSize                uint32
	blob                    *uint16
	persist, attributeCount uint32
	attributes              uintptr
	targetAlias, userName   *uint16
}

func readImageCredential() (string, error) {
	target, _ := syscall.UTF16PtrFromString(imageCredentialTarget)
	var cred *imageWinCredential
	ok, _, code := credRead.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&cred)))
	if ok == 0 || cred == nil {
		if code == syscall.ERROR_NOT_FOUND {
			return "", errors.New("尚未为当前 Windows 用户配置生图密钥")
		}
		return "", errors.New("无法从 Windows 凭据管理器读取生图密钥")
	}
	defer credFree.Call(uintptr(unsafe.Pointer(cred)))
	if cred.blob == nil || cred.blobSize == 0 || cred.blobSize%2 != 0 || cred.blobSize > 2*maxKeyUnits {
		return "", errors.New("生图凭据格式错误，请重新配置")
	}
	words := unsafe.Slice(cred.blob, cred.blobSize/2)
	defer clear(words)
	return decodeImageKey(words)
}

func saveImageCredential(key string) error {
	words, err := syscall.UTF16FromString(key)
	if err != nil {
		return errors.New("生图密钥包含无效字符")
	}
	defer clear(words)
	if err := validateKeyWords(words[:len(words)-1]); err != nil {
		return err
	}
	target, _ := syscall.UTF16PtrFromString(imageCredentialTarget)
	name, _ := syscall.UTF16PtrFromString("OpenAIImages")
	cred := imageWinCredential{
		kind: credTypeGeneric, target: target, userName: name,
		persist: credPersistLocalMachine, blob: &words[0], blobSize: uint32(2 * (len(words) - 1)),
	}
	ok, _, _ := credWrite.Call(uintptr(unsafe.Pointer(&cred)), 0)
	if ok == 0 {
		return errors.New("无法将生图密钥保存到 Windows 凭据管理器")
	}
	return nil
}

func deleteImageCredential() error {
	target, _ := syscall.UTF16PtrFromString(imageCredentialTarget)
	ok, _, code := credDelete.Call(uintptr(unsafe.Pointer(target)), credTypeGeneric, 0)
	if ok == 0 && code != syscall.ERROR_NOT_FOUND {
		return errors.New("无法从 Windows 凭据管理器删除生图密钥")
	}
	return nil
}

func validateKeyWords(words []uint16) error {
	if len(words) == 0 || len(words) > maxKeyUnits {
		return errors.New("生图密钥为空或过长")
	}
	for _, ch := range words {
		if ch < 0x21 || ch > 0x7e {
			return errors.New("生图密钥不能包含空格、控制字符或非 ASCII 字符")
		}
	}
	return nil
}

func decodeImageKey(words []uint16) (string, error) {
	if err := validateKeyWords(words); err != nil {
		return "", err
	}
	return syscall.UTF16ToString(words), nil
}

func readHiddenKey() (key string, err error) {
	const (
		processed       = 0x0001
		line            = 0x0002
		echo            = 0x0004
		virtualTerminal = 0x0200
	)
	h := syscall.Handle(os.Stdin.Fd())
	var mode uint32
	if syscall.GetConsoleMode(h, &mode) != nil {
		return "", errors.New("请在 Windows 交互式控制台输入密钥，不接受重定向或管道")
	}
	// No cooked line buffering or command history. Handle Ctrl+C ourselves
	// so the deferred mode restoration also runs on cancellation.
	raw := mode &^ (processed | line | echo | virtualTerminal)
	ok, _, _ := setConsoleMode.Call(uintptr(h), uintptr(raw))
	if ok == 0 {
		return "", errors.New("无法安全关闭控制台回显，已取消输入")
	}
	defer func() {
		if ok, _, _ := setConsoleMode.Call(uintptr(h), uintptr(mode)); ok == 0 {
			key, err = "", errors.New("无法恢复控制台模式，请关闭窗口后重新打开")
		}
	}()

	var current uint32
	if syscall.GetConsoleMode(h, &current) != nil || current&(echo|line) != 0 {
		return "", errors.New("无法确认控制台已关闭回显，已取消输入")
	}

	// Read exactly one character at a time. Never consume the next prompt's
	// input when Enter and more keystrokes are already queued together.
	return readImageKeyLine(func() (uint16, error) {
		var ch uint16
		var n uint32
		if syscall.ReadConsole(h, &ch, 1, &n, nil) != nil || n != 1 {
			return 0, errors.New("读取控制台密钥失败")
		}
		return ch, nil
	})
}

func readImageKeyLine(next func() (uint16, error)) (string, error) {
	var buf [maxKeyUnits]uint16
	defer clear(buf[:])
	n := 0
	for {
		ch, err := next()
		if err != nil {
			return "", err
		}
		switch ch {
		case '\r', '\n':
			if n == 0 {
				return "", nil
			}
			if n > len(buf) {
				return "", errors.New("生图密钥过长")
			}
			return decodeImageKey(buf[:n])
		case 3, 26:
			return "", errors.New("已取消输入")
		case '\b':
			if n > 0 {
				n--
			}
		default:
			// Drain overlong lines without re-enabling echo halfway through.
			if n < len(buf) {
				buf[n] = ch
			}
			n++
		}
	}
}
