// SPDX-License-Identifier: GPL-2.0
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func bounce(ctx context.Context, hitDir, action string) (err error) {
	switch action {
	case "link-bounce", "rebind", "none":
	default:
		return fmt.Errorf("unknown recovery action %q", action)
	}
	if hitDir == "" {
		return errors.New("bounce requires --hit DIR")
	}
	hitDir, err = filepath.Abs(hitDir)
	if err != nil {
		return err
	}
	hitDir, err = filepath.EvalSymlinks(hitDir)
	if err != nil {
		return err
	}
	parent := filepath.Dir(hitDir)
	dir, name := filepath.Dir(parent), filepath.Base(hitDir)
	if filepath.Base(parent) != "hits" || !ownDomain(filepath.Base(dir), name) {
		return errors.New("--hit must name a hit directory from a harness run")
	}
	unlock, err := lockRun(dir)
	if err != nil {
		return err
	}
	defer unlock()
	m, err := readManifest(dir)
	if err != nil {
		return err
	}
	h, err := readJSON[hitRecord](filepath.Join(hitDir, "hit.json"))
	if err != nil {
		return err
	}
	owner, err := readJSON[domainIdentity](filepath.Join(dir, "domains", name+".json"))
	if err != nil {
		return err
	}
	if h.Profile != "mini" || m.Profile != "mini" || h.RunID != m.ID || h.Name != name ||
		h.domainIdentity != owner || !uuidPattern.MatchString(h.UUID) || !h.Frozen {
		return errors.New("--hit must name a retained mini guest owned by the run")
	}

	experiment, err := os.MkdirTemp(hitDir, "bounce-"+action+"-")
	if err != nil {
		return err
	}
	state := filepath.Join(hitDir, "state.sav")
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	current, err := domainState(ctx, h.UUID)
	if err != nil {
		return err
	}
	if err := regularFile(state); errors.Is(err, os.ErrNotExist) {
		if current != "paused" {
			return fmt.Errorf("expected paused guest %s, got %s", h.Name, current)
		}
		partial := filepath.Join(experiment, "state.sav.partial")
		_ = os.WriteFile(partial, nil, 0o644) // keep the saved state readable by the invoking user
		if _, err := virsh(ctx, "save", h.UUID, partial, "--paused"); err != nil {
			return err
		}
		if err := os.Rename(partial, state); err != nil {
			_, restoreErr := virsh(ctx, "restore", partial, "--paused")
			return errors.Join(err, restoreErr)
		}
	} else if err != nil {
		return err
	} else if current == "paused" {
		if _, err := virsh(ctx, "destroy", h.UUID); err != nil {
			return err
		}
	} else if current != "shut off" {
		return fmt.Errorf("expected paused or shut-off guest %s, got %s", h.Name, current)
	}

	// Libvirt requires the saved name and UUID on restore. Restore the immutable
	// snapshot for the experiment, then restore it again to preserve the hit.
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		current, checkErr := domainState(cleanup, h.UUID)
		if checkErr == nil && current != "shut off" {
			_, checkErr = virsh(cleanup, "destroy", h.UUID)
		}
		if checkErr == nil {
			original, pathErr := restoreXML(cleanup, state, filepath.Join(hitDir, "restored-original.log"))
			if pathErr == nil {
				_, pathErr = virsh(cleanup, "restore", state, "--xml", original, "--paused")
			}
			checkErr = pathErr
		}
		if checkErr != nil {
			err = errors.Join(err, fmt.Errorf("restore original paused guest from %s: %w", state, checkErr))
		}
	}()

	config, err := restoreXML(ctx, state, filepath.Join(experiment, "serial.log"))
	if err != nil {
		return err
	}
	if _, err := virsh(ctx, "restore", state, "--xml", config, "--paused"); err != nil {
		return err
	}
	probe, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	controlConn, err := openGuestConsole(probe, h.Name)
	if err != nil {
		return err
	}
	defer controlConn.Close()
	if _, err := virsh(probe, "resume", h.UUID); err != nil {
		return err
	}
	// Input written before virsh reports the console connected is dropped.
	time.Sleep(2 * time.Second)
	result, err := recoverLink(controlConn, action)
	fmt.Print(result)
	fileErr := atomicWrite(filepath.Join(experiment, "result.txt"), []byte(result))
	return errors.Join(err, fileErr)
}

func restoreXML(ctx context.Context, state, serial string) (string, error) {
	if err := atomicWrite(serial, nil); err != nil {
		return "", err
	}
	doc, err := virsh(ctx, "save-image-dumpxml", state)
	if err != nil {
		return "", err
	}
	// Preserve every libvirt-generated element. Only the primary UART's disk
	// log destination changes, so restoring cannot truncate captured evidence.
	dec := xml.NewDecoder(strings.NewReader(doc))
	var depth, serialDepth int
	for {
		start := dec.InputOffset()
		token, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("saved XML lacks a serial log: %w", err)
		}
		switch elem := token.(type) {
		case xml.StartElement:
			depth++
			if elem.Name.Local == "serial" {
				serialDepth = depth
			}
			if serialDepth > 0 && depth == serialDepth+1 && elem.Name.Local == "log" {
				end := dec.InputOffset()
				for i := range elem.Attr {
					if elem.Attr[i].Name.Local == "file" {
						elem.Attr[i].Value = serial
					}
				}
				var tag bytes.Buffer
				enc := xml.NewEncoder(&tag)
				if err := enc.EncodeToken(elem); err != nil {
					return "", err
				}
				if err := enc.Flush(); err != nil {
					return "", err
				}
				replacement := tag.String()
				if strings.HasSuffix(doc[start:end], "/>") {
					replacement = strings.TrimSuffix(replacement, ">") + "/>"
				}
				path := filepath.Join(filepath.Dir(serial), filepath.Base(serial)+".xml")
				return path, atomicWrite(path, []byte(doc[:start]+replacement+doc[end:]))
			}
		case xml.EndElement:
			if depth == serialDepth {
				serialDepth = 0
			}
			depth--
		}
	}
}

func recoverLink(conn io.ReadWriter, action string) (string, error) {
	begin, end := "REPRO-BEGIN-"+newUUID(), "REPRO-END-"+newUUID()
	script := "printf '%s\\n' " + shellQuote(begin) + "; dev=$REPRO_IFACE; status=0; "
	switch action {
	case "link-bounce":
		script += `ip link set dev "$dev" down && sleep 0.25 && ip link set dev "$dev" up || status=1; `
	case "rebind":
		script += `device=$(readlink -f "/sys/class/net/$dev/device"); driver=$(readlink -f "$device/driver"); ` +
			`if [ -n "$device" ] && [ -n "$driver" ] && echo "${device##*/}" >"$driver/unbind" && ` +
			`echo "${device##*/}" >"$driver/bind"; then set -- "$device"/net/*; dev=${1##*/}; ` +
			`ip link set dev "$dev" up || status=1; else status=1; fi; `
	}
	script += `dhcp=skipped; if [ "$status" = 0 ]; then timeout 5 udhcpc -i "$dev" -n -q -f -t 3 -T 1 -s /run/dhcp; dhcp=$?; fi; ` +
		`printf 'interface=%s carrier=%s operstate=%s action_status=%s dhcp_status=%s\n' "$dev" ` +
		`"$(cat "/sys/class/net/$dev/carrier" 2>/dev/null)" "$(cat "/sys/class/net/$dev/operstate" 2>/dev/null)" "$status" "$dhcp"; ` +
		`ip -4 addr show dev "$dev"; printf '%s %s\n' ` + shellQuote(end) + " \"$status\"\n"
	if _, err := fmt.Fprint(conn, script); err != nil {
		return "", err
	}

	var result strings.Builder
	var receiving bool
	lines := bufio.NewScanner(conn)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		switch {
		case line == begin:
			receiving = true
		case receiving && strings.HasPrefix(line, end+" "):
			if line != end+" 0" {
				return result.String(), fmt.Errorf("guest recovery action %s failed", action)
			}
			return result.String(), nil
		case receiving:
			fmt.Fprintln(&result, line)
		}
	}
	return result.String(), errors.Join(errors.New("serial control ended before the recovery result"), lines.Err())
}
