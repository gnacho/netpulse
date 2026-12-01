package presence

import (
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

func TestPeopleCRUD(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	s := NewStore(d)
	if err := s.AddPerson(Person{Name: "Nacho", MACs: []string{"aa:bb:cc:dd:ee:ff"}, Color: "#f59e0b"}); err != nil {
		t.Fatalf("add: %v", err)
	}

	people := s.ListPeople()
	if len(people) != 1 || people[0].Name != "Nacho" {
		t.Fatalf("list: %+v", people)
	}

	if s.PersonForMAC("aa:bb:cc:dd:ee:ff") == "" {
		t.Fatal("MAC not indexed")
	}

	s.DeletePerson(people[0].ID)
	if len(s.ListPeople()) != 0 {
		t.Fatal("delete failed")
	}
}

func TestPersistence(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	s := NewStore(d)
	_ = s.AddPerson(Person{Name: "Ana", MACs: []string{"11:22:33:44:55:66"}})

	s2 := NewStore(d)
	people := s2.ListPeople()
	if len(people) != 1 || people[0].Name != "Ana" {
		t.Fatalf("persistence: %+v", people)
	}
}

func TestCurrentStatus(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	if _, err := d.Exec("INSERT INTO device_events (ts_ms, mac, state) VALUES (1000, 'AA:BB:CC:DD:EE:FF', 'online')"); err != nil {
		t.Fatalf("insert: %v", err)
	}

	s := NewStore(d)
	_ = s.AddPerson(Person{ID: "p1", Name: "Test", MACs: []string{"aa:bb:cc:dd:ee:ff"}})

	statuses := s.CurrentStatus()
	if len(statuses) != 1 || !statuses[0].Home {
		t.Fatalf("status: %+v", statuses)
	}
}

// TestPresenceStoreNormalizesAndFiltersMACs comprueba que load, AddPerson y
// UpdatePerson normalizan y deduplican las MACs descartando las inválidas, y
// que rebuildIndex nunca indexa la cadena vacía.
func TestPresenceStoreNormalizesAndFiltersMACs(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer d.Close()

	// En producción device_events guarda MACs en mayúsculas canónicas.
	if _, err := d.Exec("INSERT INTO device_events (ts_ms, mac, state) VALUES (1000, '02:00:00:00:00:AA', 'online')"); err != nil {
		t.Fatalf("sembrar device_events: %v", err)
	}
	blob := `[{"id":"p1","name":"Usuario","macs":["02:00:00:00:00:aa","02-00-00-00-00-AA","","no-es-mac"],"color":"#123456"}]`
	if _, err := d.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", peopleKey, blob); err != nil {
		t.Fatalf("sembrar kv: %v", err)
	}

	s := NewStore(d)

	t.Run("load filtra MACs inválidas, deduplica y normaliza las válidas", func(t *testing.T) {
		people := s.ListPeople()
		if len(people) != 1 || len(people[0].MACs) != 1 || people[0].MACs[0] != "02:00:00:00:00:AA" {
			t.Fatalf("esperaba solo [02:00:00:00:00:AA], obtuve %+v", people)
		}
	})

	t.Run("PersonForMAC encuentra la MAC canónica y rebuildIndex no indexa cadena vacía", func(t *testing.T) {
		if got := s.PersonForMAC("02:00:00:00:00:AA"); got != "p1" {
			t.Errorf("PersonForMAC(02:00:00:00:00:AA) = %q, esperaba p1", got)
		}
		if got := s.PersonForMAC(""); got != "" {
			t.Errorf("PersonForMAC(\"\") = %q, no debía indexarse cadena vacía", got)
		}
		if got, indexed := s.macToPerson[""]; indexed {
			t.Errorf("macToPerson[\"\"] = %q, rebuildIndex no debe indexar cadena vacía", got)
		}
	})

	t.Run("CurrentStatus casa contra device_events en mayúsculas", func(t *testing.T) {
		statuses := s.CurrentStatus()
		if len(statuses) != 1 || !statuses[0].Home || statuses[0].DevicesOnline != 1 {
			t.Fatalf("CurrentStatus = %+v, esperaba Home=true DevicesOnline=1", statuses)
		}
	})

	t.Run("AddPerson y UpdatePerson guardan MACs normalizadas sin duplicados ni inválidas", func(t *testing.T) {
		if err := s.AddPerson(Person{
			ID:   "p2",
			Name: "Usuario 2",
			MACs: []string{"02-00-00-00-00-bb", "02:00:00:00:00:BB", "", "no-es-mac"},
		}); err != nil {
			t.Fatalf("AddPerson: %v", err)
		}
		var p2 *Person
		for _, p := range s.ListPeople() {
			if p.ID == "p2" {
				cp := p
				p2 = &cp
				break
			}
		}
		if p2 == nil || len(p2.MACs) != 1 || p2.MACs[0] != "02:00:00:00:00:BB" {
			t.Fatalf("tras AddPerson esperaba [02:00:00:00:00:BB], obtuve %+v", p2)
		}
		// Comprobar también lo persistido en kv al recargar.
		reloaded := NewStore(d)
		var rp2 *Person
		for _, p := range reloaded.ListPeople() {
			if p.ID == "p2" {
				cp := p
				rp2 = &cp
				break
			}
		}
		if rp2 == nil || len(rp2.MACs) != 1 || rp2.MACs[0] != "02:00:00:00:00:BB" {
			t.Fatalf("tras recargar kv esperaba [02:00:00:00:00:BB], obtuve %+v", rp2)
		}

		if err := s.UpdatePerson(Person{
			ID:   "p2",
			Name: "Usuario 2",
			MACs: []string{"0200000000cc", "02:00:00:00:00:cc", "invalida"},
		}); err != nil {
			t.Fatalf("UpdatePerson: %v", err)
		}
		p2 = nil
		for _, p := range s.ListPeople() {
			if p.ID == "p2" {
				cp := p
				p2 = &cp
				break
			}
		}
		if p2 == nil || len(p2.MACs) != 1 || p2.MACs[0] != "02:00:00:00:00:CC" {
			t.Fatalf("tras UpdatePerson esperaba [02:00:00:00:00:CC], obtuve %+v", p2)
		}
	})
}
