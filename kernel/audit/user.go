// user.go - records programs send (W37-S06): a line "user TYPE key=value
// ..." written to /dev/audit by a login program (busybox login, su,
// passwd, dropbear: user/busybox-patches, user/net/patches), as libaudit's
// audit_log_acct_message sends Linux's, or auditctl's "-m text". The
// kernel adds who wrote it (the writer's subject: its ids, login uid,
// session, exe, tty), so a program says only what happened. TYPE is one
// of Linux's user record types; a value may be "quoted". Nothing is
// recorded with audit off (-e 0), as Linux drops them. Who may write is
// /dev/audit's mode (root's alone). Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"fmt"
	"strings"
)

// TypeUser is a record a program sent.
const TypeUser = "user"

// userTypes are Linux's user record types (include/uapi/linux/audit.h,
// 1100-1199 and AUDIT_USER) that a program may send.
var userTypes = map[string]bool{
	"USER": true, "USER_AUTH": true, "USER_ACCT": true, "USER_MGMT": true,
	"CRED_ACQ": true, "CRED_DISP": true, "USER_START": true, "USER_END": true,
	"USER_CHAUTHTOK": true, "USER_ERR": true, "CRED_REFR": true,
	"USER_LOGIN": true, "USER_LOGOUT": true, "ADD_USER": true, "DEL_USER": true,
	"ADD_GROUP": true, "DEL_GROUP": true, "USER_CMD": true, "CHGRP_ID": true,
	"GRP_AUTH": true, "GRP_CHAUTHTOK": true, "USER_ROLE_CHANGE": true,
	"USER_DEVICE": true, "USER_TTY": true,
}

const maxUserBytes = 1024 // a record's message, as Linux's MAX_AUDIT_MESSAGE_LENGTH bounds it

// SubjectWriter is a /dev/audit handle that knows its writer: kernel/proc
// writes through it with the calling thread's subject.
type SubjectWriter interface {
	WriteAs(b []byte, s *Subject) (int, error)
}

// userLine says whether line is a user record ("user ..." or "-m
// text") and gives its fields.
func userLine(line string) (Fields, bool, error) {
	switch {
	case strings.HasPrefix(line, "user "):
		f, err := userRecord(line[len("user "):])
		return f, true, err
	case strings.HasPrefix(line, "-m "):
		text := strings.TrimSpace(line[len("-m "):])
		if len(text) > maxUserBytes {
			return nil, true, fmt.Errorf("%w: a user record longer than %d bytes", ErrRule, maxUserBytes)
		}
		return Fields{"user_type": "USER", "msg": map[string]string{"text": text}}, true, nil
	}
	return nil, false, nil
}

// userRecord turns "TYPE key=value ..." into a record's fields.
func userRecord(rest string) (Fields, error) {
	typ, msg, _ := strings.Cut(strings.TrimSpace(rest), " ")
	if !userTypes[typ] {
		return nil, fmt.Errorf("%w: user record type %q", ErrRule, typ)
	}
	if len(msg) > maxUserBytes {
		return nil, fmt.Errorf("%w: a user record longer than %d bytes", ErrRule, maxUserBytes)
	}
	kv, err := pairs(msg)
	if err != nil {
		return nil, err
	}
	return Fields{"user_type": typ, "msg": kv}, nil
}

// pairs reads key=value words; a value may be "quoted" (no escapes, as
// Linux's untrusted strings are quoted or hex).
func pairs(s string) (map[string]string, error) {
	out := map[string]string{}
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		k, rest, ok := strings.Cut(s, "=")
		if !ok || k == "" || strings.ContainsAny(k, " \"") {
			return nil, fmt.Errorf("%w: user record: not key=value at %q", ErrRule, s)
		}
		var v string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				return nil, fmt.Errorf("%w: user record: %s's quote not closed", ErrRule, k)
			}
			v, s = rest[1:1+end], rest[2+end:]
		} else {
			v, s, _ = strings.Cut(rest, " ")
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("%w: user record: %s twice", ErrRule, k)
		}
		out[k] = v
	}
	return out, nil
}
