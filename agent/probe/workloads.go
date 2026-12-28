// workloads.go - la sección neutral `workloads` del payload (#2227): los
// huéspedes que corre un host clase hipervisor (pods de un nodo RKE2, VMs de
// un PVE, contenedores de un Docker). Viaja como censo, no como base de
// datos: el servidor guarda la sección tal cual y la expone en el detalle de
// la unidad; NO añade clientes al grafo de topología.
package probe

// WorkloadItem es un huésped anidado. ID es un UID estable del workload -
// nunca un índice de la lista - para que el servidor pueda seguir a un item
// entre pushes aunque la fuente reordene. Kind/State crudos de la fuente
// deben normalizarse a "unknown" por el productor, nunca viajar sin
// normalizar.
type WorkloadItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind,omitempty"`  // "pod" | "vm" | "container" | ...
	State string `json:"state,omitempty"` // "running" | "pending" | "stopped" | "unknown"
}

// Workloads es la sección aditiva: un host clase hipervisor declara aquí sus
// huéspedes. nil = sonda fallida en este push (el servidor conserva la última
// buena, la regla anti-parpadeo del contrato); Items vacío = el host no tiene
// workloads de verdad. Parent es el id estable del host, opcional.
//
// NodeRole/NodeReady son la identidad k8s del HOST cuando el productor es un
// agente de nodo: "control-plane"|"worker" y "ready"|"not-ready"|"unknown".
// Vacío = no reportado (caída de la API o host no-k8s): el panel muestra el
// censo solo, nunca una identidad adivinada.
type Workloads struct {
	Parent    string         `json:"parent,omitempty"`
	NodeRole  string         `json:"nodeRole,omitempty"`
	NodeReady string         `json:"nodeReady,omitempty"`
	Items     []WorkloadItem `json:"items,omitempty"`
}
