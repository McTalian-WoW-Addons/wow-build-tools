package toc

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/logger"
)

type GameFlavor int

const (
	Unknown GameFlavor = iota
	ClassicEra
	TbcClassic
	WotlkClassic
	CataClassic
	MistsClassic
	WodClassic // Just a guess
	LegionClassic
	BfaClassic
	SlClassic
	DfClassic
	Retail
	// Forever is the 1.60.x "WoW Forever" client line. It shares Classic Era's
	// major version, so it can only be told apart by the minor version.
	Forever
	// TitanClassic is the 3.80.x "Titan" client line. It shares Wrath Classic's
	// major version, so it too is told apart by the minor version.
	TitanClassic
)

const CurrentClassic GameFlavor = MistsClassic
const CurrentAnniversary GameFlavor = TbcClassic

// foreverMinMinorVersion is the lowest minor version of the 1.x line that
// belongs to Forever rather than Classic Era. Classic Era has stayed in the
// 1.13-1.15 range; Forever started at 1.60.
const foreverMinMinorVersion = 60

// titanMinMinorVersion is the equivalent split on the 3.x line. Wrath Classic
// has stayed in the 3.4.x range; Titan started at 3.80.
const titanMinMinorVersion = 80

func (g GameFlavor) ToString() string {
	switch g {
	case ClassicEra:
		return "classic"
	case TbcClassic:
		return "bcc"
	case WotlkClassic:
		return "wrath"
	case CataClassic:
		return "cata"
	case MistsClassic:
		return "mists"
	case WodClassic: // Just a guess
		return "wod"
	case LegionClassic:
		return "legion"
	case BfaClassic:
		return "bfa"
	case SlClassic:
		return "sl"
	case DfClassic:
		return "df"
	case Forever:
		return "forever"
	case TitanClassic:
		return "titan"
	default:
		return "retail"
	}
}

// DisplayName is the human readable name for a flavor. ToString returns the
// packager slug (Classic Era is "classic", Burning Crusade is "bcc"), which is
// right for filenames and --game-version but reads wrong in a sentence.
func (g GameFlavor) DisplayName() string {
	switch g {
	case ClassicEra:
		return "Classic Era"
	case TbcClassic:
		return "Burning Crusade Classic"
	case WotlkClassic:
		return "Wrath Classic"
	case CataClassic:
		return "Cataclysm Classic"
	case MistsClassic:
		return "Mists Classic"
	case WodClassic:
		return "Warlords Classic"
	case LegionClassic:
		return "Legion Classic"
	case BfaClassic:
		return "Battle for Azeroth Classic"
	case SlClassic:
		return "Shadowlands Classic"
	case DfClassic:
		return "Dragonflight Classic"
	case Forever:
		return "Forever"
	case TitanClassic:
		return "Titan Classic"
	default:
		return "Retail"
	}
}

// Label pairs the two for user-facing messages, e.g. "Classic Era (classic)",
// so the text reads naturally and the slug stays greppable.
func (g GameFlavor) Label() string {
	return fmt.Sprintf("%s (%s)", g.DisplayName(), g.ToString())
}

type GameVersions map[GameFlavor][]string
type GameInterfaces map[GameFlavor][]int

var gameVersions GameVersions = make(GameVersions)
var gameInterfaces GameInterfaces = make(GameInterfaces)

// ResetGameVersions forgets every registered game version and interface, which
// otherwise accumulate for the life of the process.
func ResetGameVersions() {
	gameVersions = make(GameVersions)
	gameInterfaces = make(GameInterfaces)
}

func AddGameInterface(flavor GameFlavor, version int) {
	gameInterfaces[flavor] = append(gameInterfaces[flavor], version)
}

func AddGameVersion(flavor GameFlavor, version string) {
	gameVersions[flavor] = append(gameVersions[flavor], version)
}

// getFlavorFromVersion maps a game version to its flavor. The minor version is
// required because Classic Era (1.13-1.15) and Forever (1.60+) share a major
// version.
func getFlavorFromVersion(majorVersion, minorVersion int) GameFlavor {
	switch majorVersion {
	case 1:
		if minorVersion >= foreverMinMinorVersion {
			return Forever
		}
		return ClassicEra
	case 2:
		return TbcClassic
	case 3:
		if minorVersion >= titanMinMinorVersion {
			return TitanClassic
		}
		return WotlkClassic
	case 4:
		return CataClassic
	case 5:
		return MistsClassic
	case 6:
		return WodClassic // Just a guess
	case 7:
		return LegionClassic
	case 8:
		return BfaClassic
	case 9:
		return SlClassic
	case 10:
		return DfClassic
	default:
		return Retail
	}
}

// getFlavorFromInterfaceVersion maps a packed interface version (e.g. 16001)
// to its flavor.
func getFlavorFromInterfaceVersion(interfaceVersion int) GameFlavor {
	return getFlavorFromVersion(interfaceVersion/10000, (interfaceVersion/100)%100)
}

func parseGameVersionSegment(version string) error {
	orig := strings.ToLower(version)
	switch strings.ToLower(orig) {
	case Retail.ToString(), ClassicEra.ToString(), TbcClassic.ToString(), WotlkClassic.ToString(), CataClassic.ToString(), MistsClassic.ToString(), Forever.ToString(), TitanClassic.ToString():
		return nil
	case "mainline":
		return nil
	default:
		segments := strings.Split(orig, ".")
		if len(segments) < 3 {
			return fmt.Errorf("invalid argument for game version: %s", orig)
		}
		major, err := strconv.Atoi(segments[0])
		if err != nil {
			logger.Error("%v", err)
			return fmt.Errorf("invalid argument for game version: %s", orig)
		}
		minor, err := strconv.Atoi(segments[1])
		if err != nil {
			logger.Error("%v", err)
			return fmt.Errorf("invalid argument for game version: %s", orig)
		}
		patch, err := strconv.Atoi(segments[2])
		if err != nil {
			logger.Error("%v", err)
			return fmt.Errorf("invalid argument for game version: %s", orig)
		}

		flavor := getFlavorFromVersion(major, minor)

		AddGameVersion(flavor, fmt.Sprintf("%d.%d.%d", major, minor, patch))
		interfaceVersion, err := strconv.Atoi(fmt.Sprintf("%d%02d%02d", major, minor, patch))
		if err != nil {
			logger.Error("%v", err)
			return fmt.Errorf("invalid argument for game version: %s", orig)
		}
		AddGameInterface(flavor, interfaceVersion)
	}

	return nil
}

func normalizeGameVersion(gameVersion string) error {
	if gameVersion == "" {
		return nil
	}

	var versions []string
	if strings.Contains(gameVersion, ",") {
		// If it contains a comma, split it into multiple versions
		v := strings.Split(gameVersion, ",")
		for _, version := range v {
			versions = append(versions, strings.TrimSpace(version))
		}

		for _, version := range versions {
			err := parseGameVersionSegment(version)
			if err != nil {
				return err
			}
		}
	} else {
		// Only one version specified
		err := parseGameVersionSegment(gameVersion)
		if err != nil {
			return err
		}
	}

	return nil
}

func ParseGameVersionFlag(gameVersionFlag string) error {
	return normalizeGameVersion(gameVersionFlag)
}

func GetGameFlavorVersionsMap() GameVersions {
	return gameVersions
}

func GetGameFlavorInterfacesMap() GameInterfaces {
	return gameInterfaces
}

func GetGameVersions() []string {
	var versions []string
	for _, version := range gameVersions {
		versions = append(versions, version...)
	}

	var uniqueVersions []string
	uniqueMap := make(map[string]bool)
	for _, version := range versions {
		if _, ok := uniqueMap[version]; !ok {
			uniqueMap[version] = true
			uniqueVersions = append(uniqueVersions, version)
		}
	}

	return uniqueVersions
}

func GetGameFlavors() []GameFlavor {
	var flavors []GameFlavor
	for flavor := range gameVersions {
		flavors = append(flavors, flavor)
	}
	return flavors
}
