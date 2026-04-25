package media

import (
	"bufio"
	"encoding/xml"
	"os"
	"strings"
)

type PicasaInfo struct {
	FileMetadata map[string]map[string]string
	Contacts     map[string]PicasaContact
}

type PicasaContact struct {
	ID    string `xml:"id,attr"`
	Name  string `xml:"name,attr"`
	Email string `xml:"email0,attr"`
}

type contactsXML struct {
	Contacts []PicasaContact `xml:"contact"`
}

func ParseContactsXml(path string) ([]PicasaContact, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var c contactsXML
	if err := xml.NewDecoder(file).Decode(&c); err != nil {
		return nil, err
	}

	return c.Contacts, nil
}

func ParsePicasaIni(path string) (*PicasaInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info := &PicasaInfo{
		FileMetadata: make(map[string]map[string]string),
		Contacts:     make(map[string]PicasaContact),
	}

	scanner := bufio.NewScanner(file)
	currentSection := ""

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			currentSection = line[1 : len(line)-1]
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])

		if currentSection == "Contacts" || currentSection == "Contacts2" {
			contactParts := strings.Split(val, ";")
			contact := PicasaContact{ID: key}
			if len(contactParts) > 0 {
				contact.Name = contactParts[0]
			}
			if len(contactParts) > 1 {
				contact.Email = contactParts[1]
			}
			info.Contacts[key] = contact
		} else if currentSection != "" {
			if _, ok := info.FileMetadata[currentSection]; !ok {
				info.FileMetadata[currentSection] = make(map[string]string)
			}
			info.FileMetadata[currentSection][key] = val
		}
	}

	return info, scanner.Err()
}
