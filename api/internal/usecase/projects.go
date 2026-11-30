package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/plugiit/piilot-app/api/internal/domain"
	"github.com/plugiit/piilot-app/api/internal/repository/db"
	"github.com/plugiit/piilot-app/api/internal/storage"
)

// dateLayout est le format des dates sans heure echangees avec le front.
//
// Les echeances sont des dates, pas des instants : les rendre en RFC3339
// obligerait chaque ecran a tronquer une heure qui ne veut rien dire, et ferait
// basculer une echeance d'un jour selon le fuseau du navigateur.
const dateLayout = "2006-01-02"

// Person est l'identite reduite affichee partout ou quelqu'un apparait : une
// pastille d'avatar, un nom dans une liste. Distincte de Profile, qui porte les
// permissions de l'appelant et n'a rien a faire dans une liste de projets.
type Person struct {
	ID        uuid.UUID `json:"id"`
	Firstname string    `json:"firstname"`
	Lastname  string    `json:"lastname"`
	// Initiales calculees cote serveur : les ecrans les affichent tous, et
	// chacun les recalculerait a sa facon.
	Initials  string  `json:"initials"`
	AvatarURL *string `json:"avatar_url"`
}

// ProjectListItem est une ligne de la liste des projets. Elle porte exactement
// ce que la ligne affiche, agregats compris — aucun ecran ne complete cette
// reponse par un second appel.
type ProjectListItem struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Priority    string    `json:"priority"`
	ClientID    uuid.UUID `json:"client_id"`
	ClientName  string    `json:"client_name"`
	Status      string    `json:"status"`
	Progress    int       `json:"progress"`
	HoursSold   float64   `json:"hours_sold"`
	HoursSpent  float64   `json:"hours_spent"`
	// Etat du budget, derive des deux colonnes precedentes : voir
	// budgetStateOf. Calcule ici pour que la carte, la fiche et le tableau de
	// bord appliquent le meme seuil.
	BudgetState string  `json:"budget_state"`
	StartsOn    *string `json:"starts_on"`
	DueOn       *string `json:"due_on"`
	TasksTotal  int     `json:"tasks_total"`
	TasksDone   int     `json:"tasks_done"`
	// Documents qui attendent la lecture ou l'acceptation du client.
	ClientActionsPending int      `json:"client_actions_pending"`
	Team                 []Person `json:"team"`
	// Prestations vendues. Vide quand le projet n'en releve d'aucune — un
	// chantier interne — et souvent plusieurs : une refonte, c'est du design
	// et du developpement.
	Services []ServiceTag `json:"services"`
	// Etoile de l'appelant, pas du projet : deux comptes voient la meme liste
	// dans un ordre different, et c'est voulu.
	IsFavorite bool `json:"is_favorite"`
	// Adresse du logo, nulle sans logo.
	LogoURL *string `json:"logo_url"`
}

// ProjectShortcut est un projet etoile, tel que la barre laterale le montre :
// de quoi faire un lien et poser une pastille, rien de plus. Un raccourci n'a
// pas besoin des agregats d'une ligne de tableau.
type ProjectShortcut struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Status  string    `json:"status"`
	LogoURL *string   `json:"logo_url"`
}

// ProjectPage est une page de la liste.
type ProjectPage struct {
	Items    []ProjectListItem `json:"items"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

// ProjectDetail est l'en-tete d'un projet : ce que le chassis affiche, quel que
// soit l'onglet ouvert.
type ProjectDetail struct {
	ID                 uuid.UUID `json:"id"`
	Name               string    `json:"name"`
	Description        string    `json:"description"`
	Priority           string    `json:"priority"`
	ClientID           uuid.UUID `json:"client_id"`
	ClientName         string    `json:"client_name"`
	ClientContactName  string    `json:"client_contact_name"`
	ClientContactRole  string    `json:"client_contact_role"`
	ClientContactEmail *string   `json:"client_contact_email"`
	Status             string    `json:"status"`
	Progress           int       `json:"progress"`
	HoursSold          float64   `json:"hours_sold"`
	HoursSpent         float64   `json:"hours_spent"`
	BudgetState        string    `json:"budget_state"`
	StartsOn           *string   `json:"starts_on"`
	DueOn              *string   `json:"due_on"`
	TasksTotal         int       `json:"tasks_total"`
	TasksDone          int       `json:"tasks_done"`
	// Documents qui attendent la lecture ou l'acceptation du client.
	ClientActionsPending int      `json:"client_actions_pending"`
	Team                 []Person `json:"team"`
	FigmaURL             string   `json:"figma_url"`
	ProdURL              string   `json:"prod_url"`
	PreprodURL           string   `json:"preprod_url"`
	RepoURL              string   `json:"repo_url"`
	IsFavorite           bool     `json:"is_favorite"`
	// Projet de l'agence pour elle-meme : son temps n'est pas facturable.
	IsInternal bool `json:"is_internal"`
	// Le projet traite-t-il des donnees personnelles ? Nul : la question n'a
	// pas ete posee, et l'entree en production l'exige.
	PersonalData *bool        `json:"personal_data"`
	Files        []Attachment `json:"files"`
	Services     []ServiceTag `json:"services"`
	LogoURL      *string      `json:"logo_url"`
	// Le site est surveille mais sans statistiques : le client ne voit que sa
	// disponibilite, l'equipe est invitee a lier son site Umami.
	MissingStatistics bool `json:"missing_statistics"`
}

// Attachment est une piece jointe, d'un projet ou d'une tache.
//
// La cle de stockage n'y figure pas : c'est un detail d'implementation du
// magasin, et l'exposer donnerait au client une adresse a deviner.
type Attachment struct {
	ID          uuid.UUID `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
	// Visible dans le portail client. Faux par defaut : un fichier de projet
	// est interne tant qu'on ne le partage pas.
	SharedWithClient bool `json:"shared_with_client"`
}

// ClientItem est une entree du champ « Client » du formulaire de projet.
type ClientItem struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	ContactName string    `json:"contact_name"`
	ContactRole string    `json:"contact_role"`
}

// ProjectFilters porte ce que la barre de filtres de la liste peut demander.
type ProjectFilters struct {
	Status   *string
	ClientID *uuid.UUID
	Search   *string
	// Budget restreint la liste aux projets « warning » ou « over ». Nul : pas
	// de filtre.
	Budget   *string
	Sort     string
	Dir      string
	Page     int
	PageSize int
	// Viewer decide quelles lignes remontent en tete : les favoris sont
	// attaches a un compte, pas au projet.
	Viewer uuid.UUID
}

// CreateProjectInput decrit un projet a creer.
//
// Le client est designe par son identifiant OU par son nom : le formulaire
// propose une liste, mais laisse saisir un nom inconnu plutot que d'imposer un
// detour par un ecran de creation de client qui n'existe pas encore.
type CreateProjectInput struct {
	Name        string
	Description string
	ClientID    *uuid.UUID
	ClientName  string
	Status      string
	Priority    string
	FigmaURL    string
	ProdURL     string
	PreprodURL  string
	RepoURL     string
	Progress    int
	HoursSold   float64
	StartsOn    *time.Time
	DueOn       *time.Time
	TeamIDs     []uuid.UUID
	CreatedBy   uuid.UUID
	ServiceIDs  []uuid.UUID
	// Modele dont le projet recoit les jalons, les taches et les services.
	TemplateID *uuid.UUID
	// Le projet traite-t-il des donnees personnelles ? Nul : pas encore dit.
	PersonalData *bool
	// Creer le projet dans une etape gardee malgre ce qui manque : le motif
	// (dix caracteres au moins) et la permission documents.manage.
	StageOverrideReason string
	CanOverrideStage    bool
}

// UpdateProjectInput ne porte que ce qui change : un champ absent garde sa
// valeur. Les pointeurs distinguent « non fourni » de « vide ».
type UpdateProjectInput struct {
	Name          *string
	Description   *string
	ClientID      *uuid.UUID
	Status        *string
	Priority      *string
	FigmaURL      *string
	ProdURL       *string
	PreprodURL    *string
	RepoURL       *string
	Progress      *int
	HoursSold     *float64
	IsInternal    *bool
	StartsOn      *time.Time
	ClearStartsOn bool
	DueOn         *time.Time
	ClearDueOn    bool
	// Nul quand le formulaire ne parle pas des services ; une tranche vide les
	// detache tous. La difference compte : une mise a jour partielle ne doit
	// pas effacer ce qu'elle ignore.
	ServiceIDs *[]uuid.UUID
	// Reponse sur les donnees personnelles : oui ou non, jamais remise a nul.
	PersonalData *bool
	// Passer dans une etape gardee malgre ce qui manque : le motif (dix
	// caracteres au moins) et la permission documents.manage.
	StageOverrideReason *string
	CanOverrideStage    bool
}

// Statuts acceptes, en un seul endroit. Le CHECK de la base dit la meme chose ;
// le refuser ici donne une erreur de validation lisible plutot qu'une violation
// de contrainte remontee en 500.
var projectStatuses = map[string]struct{}{
	"cadrage": {}, "production": {}, "attente": {}, "livre": {}, "hebergement": {},
}

// Priorites acceptees. Meme parti que les statuts : le CHECK de la base dit la
// meme chose, le refus ici donne une erreur de validation lisible.
var projectPriorities = map[string]struct{}{
	"low": {}, "medium": {}, "high": {},
}

// HideBudget efface ce qu'un projet dit de son budget, pour qui n'a pas a le
// connaitre. Les heures passees restent : c'est le travail de l'equipe, pas
// une donnee commerciale. Les heures vendues et l'alerte, elles, en sont.
func (p *ProjectListItem) HideBudget() {
	p.HoursSold = 0
	p.BudgetState = BudgetNone
}

// HideBudget : voir ProjectListItem.HideBudget.
func (p *ProjectDetail) HideBudget() {
	p.HoursSold = 0
	p.BudgetState = BudgetNone
}

// BudgetWarningRatio est la part des heures vendues a partir de laquelle un
// projet passe « a surveiller ». Au-dela de la totalite, il est en
// depassement.
//
// 80 % plutot qu'un seuil plus tardif : sur un projet de 30 heures, le dernier
// cinquieme represente une semaine de travail, c'est le delai qu'il faut pour
// prevenir le client avant que le depassement soit acquis.
const BudgetWarningRatio = 0.8

// Etats du budget d'un projet, du plus calme au plus urgent.
const (
	BudgetNone    = "none"    // projet interne ou sans heures vendues
	BudgetOK      = "ok"      // moins de BudgetWarningRatio consomme
	BudgetWarning = "warning" // entre BudgetWarningRatio et la totalite
	BudgetOver    = "over"    // plus d'heures consommees que vendues
)

// budgetStateOf classe un projet selon la part de son budget consommee.
//
// Un projet interne n'a pas de budget : son temps n'est pas facturable, le
// comparer a des heures vendues n'a pas de sens. Un projet sans heures vendues
// non plus — le signaler en depassement des la premiere saisie noierait les
// vrais depassements sous les projets dont on n'a simplement pas saisi le
// devis.
func budgetStateOf(sold, spent float64, internal bool) string {
	switch {
	case internal || sold <= 0:
		return BudgetNone
	case spent > sold:
		return BudgetOver
	case spent >= sold*BudgetWarningRatio:
		return BudgetWarning
	default:
		return BudgetOK
	}
}

// Etats acceptes par le filtre de la liste. « ok » et « none » n'y figurent
// pas : la liste sert a trouver les projets qui derivent, pas ceux qui vont
// bien.
var budgetFilters = map[string]struct{}{
	BudgetWarning: {}, BudgetOver: {},
}

// ValidBudgetFilter dit si `value` est un filtre de budget accepte.
func ValidBudgetFilter(value string) bool {
	_, ok := budgetFilters[value]

	return ok
}

// Colonnes de tri autorisees. La requete construit son ORDER BY a partir de
// cette valeur : la clore ici est ce qui empeche l'ecran de demander n'importe
// quoi.
var projectSorts = map[string]struct{}{
	"due": {}, "name": {}, "progress": {}, "budget": {},
}

// ProjectService porte les projets et leurs clients.
type ProjectService struct {
	pool  *pgxpool.Pool
	q     *db.Queries
	files storage.Store
	// Taille maximale d'une piece jointe, en octets.
	maxFile int64
}

// NewProjectService construit le service. Le pool sert aux creations, qui
// ecrivent le projet et son equipe dans la meme transaction.
func NewProjectService(pool *pgxpool.Pool, files storage.Store, maxFile int64) *ProjectService {
	return &ProjectService{pool: pool, q: db.New(pool), files: files, maxFile: maxFile}
}

// List renvoie une page de la liste des projets.
func (s *ProjectService) List(ctx context.Context, f ProjectFilters) (ProjectPage, error) {
	if _, ok := projectSorts[f.Sort]; !ok {
		f.Sort = "due"
	}
	if f.Dir != "desc" {
		f.Dir = "asc"
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 || f.PageSize > 100 {
		f.PageSize = 20
	}

	total, err := s.q.CountProjects(ctx, db.CountProjectsParams{
		Status:        f.Status,
		ClientID:      f.ClientID,
		Search:        f.Search,
		Budget:        f.Budget,
		BudgetWarning: BudgetWarningRatio,
	})
	if err != nil {
		return ProjectPage{}, fmt.Errorf("comptage des projets : %w", err)
	}

	rows, err := s.q.ListProjects(ctx, db.ListProjectsParams{
		ViewerID:      f.Viewer,
		Status:        f.Status,
		ClientID:      f.ClientID,
		Search:        f.Search,
		Budget:        f.Budget,
		BudgetWarning: BudgetWarningRatio,
		Sort:          f.Sort,
		Dir:           f.Dir,
		PageSize:      int32(f.PageSize),
		PageOffset:    int32((f.Page - 1) * f.PageSize),
	})
	if err != nil {
		return ProjectPage{}, fmt.Errorf("lecture des projets : %w", err)
	}

	items := make([]ProjectListItem, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
		items = append(items, ProjectListItem{
			ID:                   row.ID,
			Name:                 row.Name,
			LogoURL:              projectLogoURL(row.LogoKey),
			Description:          row.Description,
			Priority:             row.Priority,
			ClientID:             row.ClientID,
			ClientName:           row.ClientName,
			Status:               row.Status,
			Progress:             int(row.Progress),
			HoursSold:            row.HoursSold,
			HoursSpent:           row.HoursSpent,
			BudgetState:          budgetStateOf(row.HoursSold, row.HoursSpent, row.IsInternal),
			StartsOn:             formatDate(row.StartsOn),
			DueOn:                formatDate(row.DueOn),
			TasksTotal:           int(row.TasksTotal),
			TasksDone:            int(row.TasksDone),
			ClientActionsPending: int(row.ClientActionsPending),
			Team:                 []Person{},
			Services:             []ServiceTag{},
			IsFavorite:           row.IsFavorite,
		})
	}

	// Une seule requete pour les equipes de toute la page, puis repartition en
	// memoire : c'est ce qui evite les vingt allers-retours d'un N+1.
	if len(ids) > 0 {
		members, err := s.q.ListMembersOfProjects(ctx, ids)
		if err != nil {
			return ProjectPage{}, fmt.Errorf("lecture des equipes : %w", err)
		}

		byProject := make(map[uuid.UUID][]Person, len(ids))
		for _, m := range members {
			byProject[m.ProjectID] = append(byProject[m.ProjectID], Person{
				ID:        m.ID,
				Firstname: m.Firstname,
				Lastname:  m.Lastname,
				Initials:  initialsOf(m.Firstname, m.Lastname),
				AvatarURL: m.AvatarUrl,
			})
		}

		for i := range items {
			if team, ok := byProject[items[i].ID]; ok {
				items[i].Team = team
			}
		}

		// Meme parade pour les services : une collection ne se joint pas a la
		// liste, elle se charge d'un coup et se repartit ensuite.
		tags, err := s.q.ListServicesOfProjects(ctx, ids)
		if err != nil {
			return ProjectPage{}, fmt.Errorf("lecture des services : %w", err)
		}

		byService := make(map[uuid.UUID][]ServiceTag, len(ids))
		for _, t := range tags {
			byService[t.ProjectID] = append(byService[t.ProjectID], ServiceTag{
				ID: t.ID, Name: t.Name, Color: t.Color,
			})
		}

		for i := range items {
			if services, ok := byService[items[i].ID]; ok {
				items[i].Services = services
			}
		}
	}

	return ProjectPage{Items: items, Total: total, Page: f.Page, PageSize: f.PageSize}, nil
}

// Get renvoie l'en-tete d'un projet.
//
// `viewer` sert a l'etoile : elle est personnelle, donc la reponse depend de
// qui la demande. La passer explicitement evite d'aller la chercher dans le
// contexte, ce qui rendrait la fonction impossible a tester seule.
func (s *ProjectService) Get(ctx context.Context, id, viewer uuid.UUID) (ProjectDetail, error) {
	row, err := s.q.GetProject(ctx, db.GetProjectParams{ID: id, ViewerID: viewer})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDetail{}, domain.ErrNotFound
		}
		return ProjectDetail{}, fmt.Errorf("lecture du projet : %w", err)
	}

	members, err := s.q.ListMembersOfProjects(ctx, []uuid.UUID{id})
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("lecture de l'equipe : %w", err)
	}

	tags, err := s.q.ListServicesOfProjects(ctx, []uuid.UUID{id})
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("lecture des services : %w", err)
	}

	services := make([]ServiceTag, 0, len(tags))
	for _, t := range tags {
		services = append(services, ServiceTag{ID: t.ID, Name: t.Name, Color: t.Color})
	}

	team := make([]Person, 0, len(members))
	for _, m := range members {
		team = append(team, Person{
			ID:        m.ID,
			Firstname: m.Firstname,
			Lastname:  m.Lastname,
			Initials:  initialsOf(m.Firstname, m.Lastname),
			AvatarURL: m.AvatarUrl,
		})
	}

	stored, err := s.q.ListProjectFiles(ctx, &id)
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("lecture des pieces jointes : %w", err)
	}

	missingStatistics, err := s.q.ProjectMissesStatistics(ctx, id)
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("statistiques du projet : %w", err)
	}

	files := make([]Attachment, 0, len(stored))
	for _, f := range stored {
		files = append(files, Attachment{
			ID:               f.ID,
			Filename:         f.Filename,
			ContentType:      f.ContentType,
			SizeBytes:        f.SizeBytes,
			CreatedAt:        f.CreatedAt,
			SharedWithClient: f.SharedWithClient,
		})
	}

	return ProjectDetail{
		MissingStatistics:    missingStatistics,
		ID:                   row.ID,
		Name:                 row.Name,
		LogoURL:              projectLogoURL(row.LogoKey),
		Description:          row.Description,
		Priority:             row.Priority,
		FigmaURL:             row.FigmaUrl,
		ProdURL:              row.ProdUrl,
		PreprodURL:           row.PreprodUrl,
		RepoURL:              row.RepoUrl,
		IsFavorite:           row.IsFavorite,
		IsInternal:           row.IsInternal,
		PersonalData:         row.PersonalData,
		Files:                files,
		ClientID:             row.ClientID,
		ClientName:           row.ClientName,
		ClientContactName:    row.ClientContactName,
		ClientContactRole:    row.ClientContactRole,
		ClientContactEmail:   row.ClientContactEmail,
		Status:               row.Status,
		Progress:             int(row.Progress),
		HoursSold:            row.HoursSold,
		HoursSpent:           row.HoursSpent,
		BudgetState:          budgetStateOf(row.HoursSold, row.HoursSpent, row.IsInternal),
		StartsOn:             formatDate(row.StartsOn),
		DueOn:                formatDate(row.DueOn),
		TasksTotal:           int(row.TasksTotal),
		TasksDone:            int(row.TasksDone),
		ClientActionsPending: int(row.ClientActionsPending),
		Team:                 team,
		Services:             services,
	}, nil
}

// Create cree un projet, son client si besoin, et son equipe.
//
// Le tout dans une transaction : un projet sans son equipe, ou un client cree
// pour un projet qui echoue ensuite, laisserait la base dans un etat que
// personne n'a demande.
func (s *ProjectService) Create(ctx context.Context, in CreateProjectInput) (ProjectDetail, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"name": "Le nom du projet est requis",
		})
	}

	if in.Status == "" {
		in.Status = "cadrage"
	}
	if _, ok := projectStatuses[in.Status]; !ok {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"status": "Statut inconnu",
		})
	}

	if in.Priority == "" {
		in.Priority = "medium"
	}
	if _, ok := projectPriorities[in.Priority]; !ok {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"priority": "Priorité inconnue",
		})
	}

	in.FigmaURL = strings.TrimSpace(in.FigmaURL)
	in.ProdURL = strings.TrimSpace(in.ProdURL)
	in.PreprodURL = strings.TrimSpace(in.PreprodURL)
	if repo, err := cleanRepoURL(in.RepoURL); err != nil {
		return ProjectDetail{}, err
	} else {
		in.RepoURL = repo
	}

	for _, link := range []struct {
		field string
		value string
	}{
		{"figma_url", in.FigmaURL},
		{"prod_url", in.ProdURL},
		{"preprod_url", in.PreprodURL},
	} {
		if err := validateLink(link.field, link.value); err != nil {
			return ProjectDetail{}, err
		}
	}
	if in.Progress < 0 || in.Progress > 100 {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"progress": "L'avancement va de 0 à 100",
		})
	}
	if in.HoursSold < 0 {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"hours_sold": "Les heures vendues ne peuvent pas être négatives",
		})
	}
	if in.StartsOn != nil && in.DueOn != nil && in.DueOn.Before(*in.StartsOn) {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"due_on": "L'échéance précède la date de début",
		})
	}
	if in.ClientID == nil && strings.TrimSpace(in.ClientName) == "" {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"client": "Un projet appartient à un client",
		})
	}
	reason, err := stageOverrideReason(in.StageOverrideReason != "", in.StageOverrideReason, in.CanOverrideStage)
	if err != nil {
		return ProjectDetail{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)

	clientID, err := s.resolveClient(ctx, qtx, in.ClientID, in.ClientName)
	if err != nil {
		return ProjectDetail{}, err
	}

	// L'identifiant est tire ici : la derogation doit le designer avant
	// l'insertion, que le controle des etapes juge.
	projectID := uuid.New()
	var missing []string
	if reason != "" {
		if missing, err = qtx.StageMissingFor(ctx, db.StageMissingForParams{
			ProjectID: projectID, Internal: false, Personal: in.PersonalData, Stage: in.Status,
		}); err != nil {
			return ProjectDetail{}, fmt.Errorf("controle de l'etape : %w", err)
		}
		if len(missing) > 0 {
			if err := qtx.SetStageOverride(ctx, projectID.String()); err != nil {
				return ProjectDetail{}, fmt.Errorf("derogation d'etape : %w", err)
			}
		}
	}

	project, err := qtx.CreateProject(ctx, db.CreateProjectParams{
		ID:           &projectID,
		ClientID:     clientID,
		Name:         name,
		Description:  strings.TrimSpace(in.Description),
		Status:       in.Status,
		Priority:     in.Priority,
		FigmaUrl:     in.FigmaURL,
		ProdUrl:      in.ProdURL,
		PreprodUrl:   in.PreprodURL,
		RepoUrl:      in.RepoURL,
		Progress:     int16(in.Progress),
		HoursSold:    in.HoursSold,
		StartsOn:     in.StartsOn,
		DueOn:        in.DueOn,
		CreatedBy:    &in.CreatedBy,
		PersonalData: in.PersonalData,
	})
	if err != nil {
		if blocked, ok := stageBlocked(err, in.Status); ok {
			return ProjectDetail{}, blocked
		}
		return ProjectDetail{}, fmt.Errorf("creation du projet : %w", err)
	}

	if len(missing) > 0 {
		if err := qtx.InsertStageOverride(ctx, db.InsertStageOverrideParams{
			ProjectID: project.ID, FromStatus: "", ToStatus: in.Status, Missing: missing, Reason: reason, CreatedBy: in.CreatedBy,
		}); err != nil {
			return ProjectDetail{}, fmt.Errorf("inscription de la derogation : %w", err)
		}
	}

	for _, member := range in.TeamIDs {
		if err := qtx.AddProjectMember(ctx, db.AddProjectMemberParams{
			ProjectID: project.ID,
			UserID:    member,
		}); err != nil {
			return ProjectDetail{}, fmt.Errorf("affectation de l'equipe : %w", err)
		}
	}

	for _, serviceID := range in.ServiceIDs {
		if err := qtx.AddProjectService(ctx, db.AddProjectServiceParams{
			ProjectID: project.ID,
			ServiceID: serviceID,
		}); err != nil {
			// Un service inconnu est une faute de la requete, pas une panne.
			if isForeignKeyViolation(err) {
				return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
					"service_ids": "Un des services n'existe pas",
				})
			}

			return ProjectDetail{}, fmt.Errorf("affectation des services : %w", err)
		}
	}

	if in.TemplateID != nil {
		start := agencyToday(time.Now())
		if in.StartsOn != nil {
			start = *in.StartsOn
		}

		if err := applyTemplate(ctx, qtx, *in.TemplateID, project.ID, start, in.CreatedBy); err != nil {
			return ProjectDetail{}, err
		}
	}

	if err := recordProjectEvent(ctx, qtx, project.ID, InteractionProjectCreated, &in.CreatedBy, map[string]any{
		"title": name,
	}); err != nil {
		return ProjectDetail{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ProjectDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, project.ID, in.CreatedBy)
}

// resolveClient retrouve le client designe, ou le cree a partir de son nom.
//
// La recherche par nom precede la creation : saisir « Novaterre » alors que le
// client existe deja doit le reutiliser, pas creer un doublon que l'index
// unique refuserait de toute facon.
func (s *ProjectService) resolveClient(ctx context.Context, q *db.Queries, id *uuid.UUID, name string) (uuid.UUID, error) {
	if id != nil {
		client, err := q.GetClientByID(ctx, *id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return uuid.Nil, domain.ErrValidation.WithDetails(map[string]any{
					"client": "Client introuvable",
				})
			}
			return uuid.Nil, fmt.Errorf("lecture du client : %w", err)
		}
		return client.ID, nil
	}

	trimmed := strings.TrimSpace(name)

	existing, err := q.GetClientByName(ctx, trimmed)
	if err == nil {
		return existing.ID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("recherche du client : %w", err)
	}

	created, err := q.CreateClient(ctx, trimmed)
	if err != nil {
		return uuid.Nil, fmt.Errorf("creation du client : %w", err)
	}

	return created.ID, nil
}

// Update modifie un projet.
func (s *ProjectService) Update(ctx context.Context, id, viewer uuid.UUID, in UpdateProjectInput) (ProjectDetail, error) {
	if in.Status != nil {
		if _, ok := projectStatuses[*in.Status]; !ok {
			return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
				"status": "Statut inconnu",
			})
		}
	}
	if in.Priority != nil {
		if _, ok := projectPriorities[*in.Priority]; !ok {
			return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
				"priority": "Priorité inconnue",
			})
		}
	}
	// La creation refusait deja un budget negatif, pas la modification : la
	// valeur filait jusqu'a la contrainte de base, qui la rejetait en erreur
	// interne. Une saisie fautive doit rendre 422, pas 500.
	if in.HoursSold != nil && *in.HoursSold < 0 {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"hours_sold": "Les heures vendues ne peuvent pas être négatives",
		})
	}
	for _, link := range []struct {
		field string
		value **string
	}{
		{"figma_url", &in.FigmaURL},
		{"prod_url", &in.ProdURL},
		{"preprod_url", &in.PreprodURL},
	} {
		if *link.value == nil {
			continue
		}

		trimmed := strings.TrimSpace(**link.value)
		if err := validateLink(link.field, trimmed); err != nil {
			return ProjectDetail{}, err
		}

		*link.value = &trimmed
	}
	if in.RepoURL != nil {
		repo, err := cleanRepoURL(*in.RepoURL)
		if err != nil {
			return ProjectDetail{}, err
		}
		in.RepoURL = &repo
	}
	if in.Progress != nil && (*in.Progress < 0 || *in.Progress > 100) {
		return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
			"progress": "L'avancement va de 0 à 100",
		})
	}

	var progress *int16
	if in.Progress != nil {
		value := int16(*in.Progress)
		progress = &value
	}

	reason, err := stageOverrideReason(in.StageOverrideReason != nil, textOf(in.StageOverrideReason), in.CanOverrideStage)
	if err != nil {
		return ProjectDetail{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	current, err := q.LockProjectStage(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDetail{}, domain.ErrNotFound
		}
		return ProjectDetail{}, fmt.Errorf("lecture du projet : %w", err)
	}
	target := current.Status
	if in.Status != nil {
		target = *in.Status
	}

	// Une derogation : ce qui manque s'inscrit avec son motif, puis le
	// controle laisse passer ce seul projet, le temps de cette transaction.
	if reason != "" {
		internal, personal := current.IsInternal, current.PersonalData
		if in.IsInternal != nil {
			internal = *in.IsInternal
		}
		if in.PersonalData != nil {
			personal = in.PersonalData
		}
		entering := target != current.Status || (current.IsInternal && !internal)
		missing, err := q.StageMissingFor(ctx, db.StageMissingForParams{
			ProjectID: id, Internal: internal, Personal: personal, Stage: target,
		})
		if err != nil {
			return ProjectDetail{}, fmt.Errorf("controle de l'etape : %w", err)
		}
		if entering && len(missing) > 0 {
			if err := q.InsertStageOverride(ctx, db.InsertStageOverrideParams{
				ProjectID: id, FromStatus: current.Status, ToStatus: target, Missing: missing, Reason: reason, CreatedBy: viewer,
			}); err != nil {
				return ProjectDetail{}, fmt.Errorf("inscription de la derogation : %w", err)
			}
			if err := q.SetStageOverride(ctx, id.String()); err != nil {
				return ProjectDetail{}, fmt.Errorf("derogation d'etape : %w", err)
			}
		}
	}

	if _, err := q.UpdateProject(ctx, db.UpdateProjectParams{
		ID:            id,
		Name:          in.Name,
		Description:   in.Description,
		Status:        in.Status,
		Priority:      in.Priority,
		FigmaUrl:      in.FigmaURL,
		ProdUrl:       in.ProdURL,
		PreprodUrl:    in.PreprodURL,
		RepoUrl:       in.RepoURL,
		Progress:      progress,
		HoursSold:     in.HoursSold,
		IsInternal:    in.IsInternal,
		PersonalData:  in.PersonalData,
		ClientID:      in.ClientID,
		StartsOn:      in.StartsOn,
		ClearStartsOn: in.ClearStartsOn,
		DueOn:         in.DueOn,
		ClearDueOn:    in.ClearDueOn,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectDetail{}, domain.ErrNotFound
		}
		if isEvidenceClientLock(err) {
			return ProjectDetail{}, ErrProjectClientLocked
		}
		if blocked, ok := stageBlocked(err, target); ok {
			return ProjectDetail{}, blocked
		}
		return ProjectDetail{}, fmt.Errorf("mise a jour du projet : %w", err)
	}

	// Nul quand le formulaire ne parle pas des services : ce qu'une mise a jour
	// partielle ignore, elle ne doit pas l'effacer. Une tranche vide, elle,
	// detache tout — c'est ce que dit un selecteur qu'on a vide.
	if in.ServiceIDs != nil {
		if err := q.SetProjectServices(ctx, id); err != nil {
			return ProjectDetail{}, fmt.Errorf("remise a zero des services : %w", err)
		}

		for _, serviceID := range *in.ServiceIDs {
			if err := q.AddProjectService(ctx, db.AddProjectServiceParams{
				ProjectID: id,
				ServiceID: serviceID,
			}); err != nil {
				if isForeignKeyViolation(err) {
					return ProjectDetail{}, domain.ErrValidation.WithDetails(map[string]any{
						"service_ids": "Un des services n'existe pas",
					})
				}

				return ProjectDetail{}, fmt.Errorf("affectation des services : %w", err)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ProjectDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, id, viewer)
}

// Delete efface un projet logiquement. Ses taches restent en base, rattachees :
// restaurer le projet doit les retrouver.
func (s *ProjectService) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.q.SoftDeleteProject(ctx, id); err != nil {
		return fmt.Errorf("suppression du projet : %w", err)
	}
	return nil
}

// SetTeam remplace l'equipe affectee.
func (s *ProjectService) SetTeam(ctx context.Context, id, viewer uuid.UUID, userIDs []uuid.UUID) (ProjectDetail, error) {
	current, err := s.q.ListMembersOfProjects(ctx, []uuid.UUID{id})
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("lecture de l'equipe : %w", err)
	}

	wanted := make(map[uuid.UUID]struct{}, len(userIDs))
	for _, userID := range userIDs {
		wanted[userID] = struct{}{}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ProjectDetail{}, fmt.Errorf("ouverture de la transaction : %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)

	for _, member := range current {
		if _, keep := wanted[member.ID]; !keep {
			if err := qtx.RemoveProjectMember(ctx, db.RemoveProjectMemberParams{
				ProjectID: id,
				UserID:    member.ID,
			}); err != nil {
				return ProjectDetail{}, fmt.Errorf("retrait d'un membre : %w", err)
			}
		}
	}

	for _, userID := range userIDs {
		if err := qtx.AddProjectMember(ctx, db.AddProjectMemberParams{
			ProjectID: id,
			UserID:    userID,
		}); err != nil {
			return ProjectDetail{}, fmt.Errorf("ajout d'un membre : %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ProjectDetail{}, fmt.Errorf("validation de la transaction : %w", err)
	}

	return s.Get(ctx, id, viewer)
}

// ListPeople liste les comptes internes.
//
// Sert les champs d'affectation : equipe d'un projet, assignes d'une tache.
// Les comptes clients en sont exclus — on n'assigne pas une tache de
// production a quelqu'un qui n'a acces qu'au portail.
func (s *ProjectService) ListPeople(ctx context.Context) ([]Person, error) {
	people := make([]Person, 0)

	for _, role := range []string{"admin", "team"} {
		rows, err := s.q.ListUsers(ctx, db.ListUsersParams{
			Role:       &role,
			PageSize:   100,
			PageOffset: 0,
		})
		if err != nil {
			return nil, fmt.Errorf("lecture des comptes : %w", err)
		}

		for _, row := range rows {
			people = append(people, Person{
				ID:        row.ID,
				Firstname: row.Firstname,
				Lastname:  row.Lastname,
				Initials:  initialsOf(row.Firstname, row.Lastname),
				AvatarURL: row.AvatarUrl,
			})
		}
	}

	return people, nil
}

// ListClients sert le champ « Client » du formulaire de projet.
func (s *ProjectService) ListClients(ctx context.Context, search *string, page, pageSize int) ([]ClientItem, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 50
	}

	rows, err := s.q.ListClients(ctx, db.ListClientsParams{
		Search:     search,
		PageSize:   int32(pageSize),
		PageOffset: int32((page - 1) * pageSize),
	})
	if err != nil {
		return nil, fmt.Errorf("lecture des clients : %w", err)
	}

	items := make([]ClientItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, ClientItem{
			ID:          row.ID,
			Name:        row.Name,
			ContactName: row.ContactName,
			ContactRole: row.ContactRole,
		})
	}

	return items, nil
}

// formatDate rend une date sans heure, ou nil.
func formatDate(value *time.Time) *string {
	if value == nil {
		return nil
	}

	formatted := value.Format(dateLayout)

	return &formatted
}

// initialsOf compose les initiales affichees dans les pastilles.
//
// Une seule lettre quand le nom manque : « M » vaut mieux qu'une pastille vide
// ou qu'un point d'interrogation.
func initialsOf(firstname, lastname string) string {
	var initials strings.Builder

	for _, part := range []string{firstname, lastname} {
		for _, r := range part {
			initials.WriteRune(r)
			break
		}
	}

	return strings.ToUpper(initials.String())
}

// isForeignKeyViolation reconnait une cle etrangere refusee par Postgres.
//
// C'est ce qui distingue « le projet que tu references n'existe pas » — une
// faute de la requete, donc un 422 — d'une panne de base, qui merite un 500.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// isUniqueViolation reconnait une contrainte d'unicite violee.
//
// L'unicite est arbitree par la base et non par une lecture prealable : entre
// le SELECT et l'INSERT, deux requetes simultanees passeraient toutes les deux.
// ErrStageBlocked : le projet n'a pas ce qu'exige l'etape demandee. Les
// details portent l'etape et les manques, par codes : l'ecran les traduit.
func ErrStageBlocked(status string, missing []string) *domain.Error {
	return &domain.Error{
		Status: http.StatusConflict, Code: "STAGE_BLOCKED",
		Message: "Ce projet n'a pas ce qu'exige cette étape",
		Details: map[string]any{"status": status, "missing": missing},
	}
}

// stageBlocked reconnait le refus du controle des etapes (SQLSTATE PI409,
// manques dans le detail) et le traduit.
func stageBlocked(err error, status string) (*domain.Error, bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "PI409" {
		return nil, false
	}
	missing := []string{}
	for _, code := range strings.Split(pgErr.Detail, ",") {
		if code = strings.TrimSpace(code); code != "" {
			missing = append(missing, code)
		}
	}
	return ErrStageBlocked(status, missing), true
}

// StageOverride est un passage d'etape fait malgre un manque.
type StageOverride struct {
	ID         uuid.UUID `json:"id"`
	FromStatus string    `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	Missing    []string  `json:"missing"`
	Reason     string    `json:"reason"`
	By         string    `json:"by"`
	At         time.Time `json:"at"`
}

// ProjectStage dit ou en est un projet face aux etapes gardees : ce qui lui
// manque pour la production et pour la livraison, et les derogations passees.
type ProjectStage struct {
	Status            string          `json:"status"`
	IsInternal        bool            `json:"is_internal"`
	PersonalData      *bool           `json:"personal_data"`
	MissingProduction []string        `json:"missing_production"`
	MissingDelivery   []string        `json:"missing_delivery"`
	Overrides         []StageOverride `json:"overrides"`
}

// projectStage lit l'etape d'un projet. La regle est celle de la base
// (project_stage_missing) : l'ecran affiche ce que le controle refuserait.
func projectStage(ctx context.Context, q *db.Queries, projectID uuid.UUID) (ProjectStage, error) {
	row, err := q.GetProjectStage(ctx, projectID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProjectStage{}, domain.ErrNotFound
		}
		return ProjectStage{}, fmt.Errorf("etape du projet : %w", err)
	}
	overrides, err := q.ListStageOverrides(ctx, projectID)
	if err != nil {
		return ProjectStage{}, fmt.Errorf("derogations du projet : %w", err)
	}
	out := ProjectStage{
		Status: row.Status, IsInternal: row.IsInternal, PersonalData: row.PersonalData,
		MissingProduction: row.MissingProduction, MissingDelivery: row.MissingDelivery,
		Overrides: make([]StageOverride, 0, len(overrides)),
	}
	if out.MissingProduction == nil {
		out.MissingProduction = []string{}
	}
	if out.MissingDelivery == nil {
		out.MissingDelivery = []string{}
	}
	for _, o := range overrides {
		out.Overrides = append(out.Overrides, StageOverride{
			ID: o.ID, FromStatus: o.FromStatus, ToStatus: o.ToStatus, Missing: o.Missing,
			Reason: o.Reason, By: o.CreatedByEmail, At: o.CreatedAt,
		})
	}
	return out, nil
}

// minOverrideReason : un motif de derogation dit pourquoi, pas « ok ».
const minOverrideReason = 10

// stageOverrideReason verifie une demande de derogation : la permission, et
// un motif d'au moins dix caracteres. Rend le motif nettoye, vide sans
// demande.
func stageOverrideReason(asked bool, raw string, allowed bool) (string, error) {
	if !asked {
		return "", nil
	}
	if !allowed {
		return "", domain.ErrForbidden.WithMessage("Passer outre une étape demande la permission documents.manage")
	}
	reason := strings.TrimSpace(raw)
	if len([]rune(reason)) < minOverrideReason {
		return "", domain.ErrValidation.WithDetails(map[string]any{
			"stage_override_reason": fmt.Sprintf("Le motif fait au moins %d caractères", minOverrideReason),
		})
	}
	if len([]rune(reason)) > 1000 {
		return "", domain.ErrValidation.WithDetails(map[string]any{
			"stage_override_reason": "Le motif ne dépasse pas 1000 caractères",
		})
	}
	return reason, nil
}

// ErrProjectClientLocked : le projet porte des documents publies ou des
// accuses ; le changer de client montrerait au nouveau les pieces de l'ancien.
var ErrProjectClientLocked = &domain.Error{
	Status: http.StatusConflict, Code: "PROJECT_CLIENT_LOCKED",
	Message: "Ce projet porte des documents publiés au client : il ne change plus de client",
}

// isEvidenceClientLock reconnait le refus pose par le declencheur
// projects_keep_evidence_client (SQLSTATE propre a Piilot).
func isEvidenceClientLock(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == "PI410"
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// weekStartOf rend le lundi de la semaine de `day`.
//
// Lundi et non dimanche : c'est le debut de la semaine de travail, et celui
// que la saisie du temps affiche.
func weekStartOf(day time.Time) time.Time {
	offset := (int(day.Weekday()) + 6) % 7

	return day.AddDate(0, 0, -offset)
}

// Metric est un chiffre du tableau de bord et son evolution.
//
// `Change` est nul quand la periode precedente etait vide : une progression
// depuis zero n'est pas « +100 % », c'est un demarrage, et l'ecran doit pouvoir
// dire qu'il n'y a rien a comparer plutot que d'afficher un pourcentage qui ne
// veut rien dire.
type Metric struct {
	Value  float64  `json:"value"`
	Change *float64 `json:"change"`
}

// DashboardSummary porte les chiffres d'en-tete du module.
//
// Pas de chiffre d'affaires : la facturation ne fait pas partie de ce projet.
// Les heures vendues sont la donnee la plus proche qui lui appartienne.
type DashboardSummary struct {
	Projects  Metric `json:"projects"`
	Clients   Metric `json:"clients"`
	HoursSold Metric `json:"hours_sold"`
	// Les projets par statut, pour la barre de la tuile des projets.
	ProjectsByStatus []StatusCount `json:"projects_by_status"`
	// Les douze derniers mois, le plus ancien d'abord : les courbes des
	// tuiles des clients et des heures vendues.
	Months []DashboardMonth `json:"months"`
	Time   TimeSummary      `json:"time"`
	// Avancement des taches par nature. Vide tant qu'aucune tache n'existe :
	// l'ecran montre alors un panneau vide plutot que des chiffres inventes.
	TaskProgress []TaskProgress `json:"task_progress"`
	// Projets en cours qui derivent sur leur budget.
	Budget BudgetAlerts `json:"budget"`
	// Projets en cours les plus avances dans leur budget, huit au plus.
	Workload []ProjectLoad `json:"workload"`
	// Membres de l'equipe et leur temps du jour et de la semaine.
	Team []TeamDay `json:"team"`
	// Activite de l'annee civile en cours, un element par jour actif.
	Activity []DayActivity `json:"activity"`
}

// StatusCount est un segment de la barre des projets par statut.
type StatusCount struct {
	Status   string `json:"status"`
	Projects int    `json:"projects"`
}

// DashboardMonth est un mois des courbes d'en-tete.
type DashboardMonth struct {
	// Premier jour du mois, AAAA-MM-JJ.
	Month string `json:"month"`
	// Clients existants a la fin du mois.
	ClientsTotal int `json:"clients_total"`
	// Heures vendues sur les projets ouverts dans le mois.
	HoursSold float64 `json:"hours_sold"`
}

// BudgetAlerts compte les projets en cours par etat de budget derivant.
type BudgetAlerts struct {
	Warning int `json:"warning"`
	Over    int `json:"over"`
}

// ProjectLoad est une barre du graphique « Charge par projet ».
type ProjectLoad struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	ClientName  string    `json:"client_name"`
	HoursSold   float64   `json:"hours_sold"`
	HoursSpent  float64   `json:"hours_spent"`
	BudgetState string    `json:"budget_state"`
}

// TeamDay est une ligne de la carte « Equipe aujourd'hui ».
//
// Des minutes et non des heures decimales : la carte affiche « 3 h 10 », et
// une conversion en flottant puis retour perdrait la minute en route.
type TeamDay struct {
	Person               Person `json:"person"`
	TodayMinutes         int    `json:"today_minutes"`
	TodayBillableMinutes int    `json:"today_billable_minutes"`
	// Depuis lundi, aujourd'hui compris : la charge de la semaine.
	WeekMinutes int `json:"week_minutes"`
	// Projet et tache de la derniere saisie du jour. Chaines vides sans saisie
	// aujourd'hui ; la tache l'est aussi quand la saisie n'en portait pas.
	LastProject string `json:"last_project"`
	LastTask    string `json:"last_task"`
}

// DayActivity est une case de la carte « Activite par jour ».
type DayActivity struct {
	Day          string `json:"day"`
	Tasks        int    `json:"tasks"`
	Tickets      int    `json:"tickets"`
	Deliverables int    `json:"deliverables"`
}

// TimeSummary repartit le temps saisi entre facturable et non facturable.
//
// Une heure est facturable quand son projet n'est pas interne. Le budget est
// ce qui a ete vendu sur les projets clients ; le restant est ce qui reste a
// consommer de ce budget, jamais negatif : un depassement se lit dans l'ecart
// entre facturable et budget, pas dans un restant sous zero.
//
// Pas de montant en euros : l'agence n'a pas de taux horaire dans Piilot.
type TimeSummary struct {
	BudgetHours      float64 `json:"budget_hours"`
	BillableHours    float64 `json:"billable_hours"`
	NonBillableHours float64 `json:"non_billable_hours"`
	RemainingHours   float64 `json:"remaining_hours"`
}

// TaskProgress est une ligne du graphique « Avancement des taches » : une
// nature de tache, et ce qu'elle porte par etat.
//
// « En cours » agrege `progress` et `review` : le graphique n'a que trois
// etats places, et une tache en relecture est commencee sans etre finie.
type TaskProgress struct {
	Tag      string `json:"tag"`
	Todo     int    `json:"todo"`
	Progress int    `json:"progress"`
	Done     int    `json:"done"`
}

// Dashboard renvoie tout le tableau de bord en un appel.
//
// Cinq requetes, toutes lues sur des colonnes precalculees ou bornees : les
// chiffres d'en-tete, l'avancement des taches, la charge par projet, l'equipe
// de la semaine et l'activite de l'annee. Chacune sert un bloc different de
// l'ecran ; les fondre en une seule ne ferait qu'une requete illisible.
//
// « Aujourd'hui » est le jour du fuseau du serveur (TZ dans l'image), pas
// celui de la base : c'est ce fuseau que la saisie du temps utilise pour
// dater une journee.
func (s *ProjectService) Dashboard(ctx context.Context) (DashboardSummary, error) {
	return s.dashboardAt(ctx, time.Now())
}

func (s *ProjectService) dashboardAt(ctx context.Context, now time.Time) (DashboardSummary, error) {
	row, err := s.q.GetDashboardStats(ctx, BudgetWarningRatio)
	if err != nil {
		return DashboardSummary{}, fmt.Errorf("lecture des agregats : %w", err)
	}

	statuses, err := s.q.CountProjectsByStatus(ctx)
	if err != nil {
		return DashboardSummary{}, fmt.Errorf("projets par statut : %w", err)
	}

	byStatus := make([]StatusCount, 0, len(statuses))
	for _, st := range statuses {
		byStatus = append(byStatus, StatusCount{Status: st.Status, Projects: int(st.Projects)})
	}

	monthRows, err := s.q.ListDashboardMonths(ctx)
	if err != nil {
		return DashboardSummary{}, fmt.Errorf("douze derniers mois : %w", err)
	}

	months := make([]DashboardMonth, 0, len(monthRows))
	for _, m := range monthRows {
		months = append(months, DashboardMonth{
			Month:        m.Month.Format(dateLayout),
			ClientsTotal: int(m.ClientsTotal),
			HoursSold:    m.HoursSold,
		})
	}

	rows, err := s.q.GetTaskProgressByTag(ctx)
	if err != nil {
		return DashboardSummary{}, fmt.Errorf("avancement des taches : %w", err)
	}

	progress := make([]TaskProgress, 0, len(rows))
	for _, r := range rows {
		progress = append(progress, TaskProgress{
			Tag:      r.Tag,
			Todo:     int(r.Todo),
			Progress: int(r.Progress),
			Done:     int(r.Done),
		})
	}

	loads, err := s.q.ListProjectWorkload(ctx)
	if err != nil {
		return DashboardSummary{}, fmt.Errorf("charge par projet : %w", err)
	}

	workload := make([]ProjectLoad, 0, len(loads))
	for _, l := range loads {
		workload = append(workload, ProjectLoad{
			ID:          l.ID,
			Name:        l.Name,
			ClientName:  l.ClientName,
			HoursSold:   l.HoursSold,
			HoursSpent:  l.HoursSpent,
			BudgetState: budgetStateOf(l.HoursSold, l.HoursSpent, false),
		})
	}

	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	members, err := s.q.ListTeamDay(ctx, db.ListTeamDayParams{
		Today:     today,
		WeekStart: weekStartOf(today),
	})
	if err != nil {
		return DashboardSummary{}, fmt.Errorf("equipe du jour : %w", err)
	}

	team := make([]TeamDay, 0, len(members))
	for _, m := range members {
		team = append(team, TeamDay{
			Person: Person{
				ID:        m.ID,
				Firstname: m.Firstname,
				Lastname:  m.Lastname,
				Initials:  initialsOf(m.Firstname, m.Lastname),
				AvatarURL: m.AvatarUrl,
			},
			TodayMinutes:         int(m.TodayMinutes),
			TodayBillableMinutes: int(m.TodayBillableMinutes),
			WeekMinutes:          int(m.WeekMinutes),
			LastProject:          m.LastProject,
			LastTask:             m.LastTask,
		})
	}

	days, err := s.q.ListDailyActivity(ctx, db.ListDailyActivityParams{
		FromDay: time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, time.UTC),
		ToDay:   time.Date(now.Year(), time.December, 31, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		return DashboardSummary{}, fmt.Errorf("activite par jour : %w", err)
	}

	activity := make([]DayActivity, 0, len(days))
	for _, d := range days {
		activity = append(activity, DayActivity{
			Day:          d.Day.Format(dateLayout),
			Tasks:        int(d.TasksDone),
			Tickets:      int(d.TicketsOpened),
			Deliverables: int(d.DeliverablesSubmitted),
		})
	}

	return DashboardSummary{
		Budget:           BudgetAlerts{Warning: int(row.BudgetWarning), Over: int(row.BudgetOver)},
		Workload:         workload,
		Team:             team,
		Activity:         activity,
		Projects:         metricOf(float64(row.ProjectsTotal), float64(row.ProjectsRecent), float64(row.ProjectsPrevious)),
		Clients:          metricOf(float64(row.ClientsTotal), float64(row.ClientsRecent), float64(row.ClientsPrevious)),
		HoursSold:        metricOf(row.HoursTotal, row.HoursRecent, row.HoursPrevious),
		ProjectsByStatus: byStatus,
		Months:           months,
		Time: TimeSummary{
			BudgetHours:      row.TimeBudget,
			BillableHours:    row.TimeBillable,
			NonBillableHours: row.TimeNonBillable,
			RemainingHours:   max(row.TimeBudget-row.TimeBillable, 0),
		},
		TaskProgress: progress,
	}, nil
}

// metricOf compose un chiffre et sa variation d'une periode a l'autre.
func metricOf(total, recent, previous float64) Metric {
	if previous == 0 {
		return Metric{Value: total}
	}

	change := ((recent - previous) / previous) * 100

	return Metric{Value: total, Change: &change}
}

// validateLink n'accepte qu'une adresse http(s), ou rien.
//
// C'est une adresse que la fiche projet rend cliquable : laisser passer un
// `javascript:` reviendrait a offrir une execution de script a qui peut
// modifier un projet.
func validateLink(field, raw string) error {
	if raw == "" {
		return nil
	}

	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return domain.ErrValidation.WithDetails(map[string]any{
			field: "Le lien doit être une adresse http(s)",
		})
	}

	return nil
}

// AddFile enregistre une piece jointe et rend sa fiche.
//
// Le fichier part sur le disque avant la ligne de base, parce qu'on ne connait
// sa taille qu'une fois ecrit. Si l'insertion echoue ensuite, le fichier est
// efface : mieux vaut un octet perdu qu'un fichier orphelin que plus rien ne
// designe.
func (s *ProjectService) AddFile(
	ctx context.Context,
	projectID, uploader uuid.UUID,
	filename, contentType string,
	content io.Reader,
) (Attachment, error) {
	filename = strings.TrimSpace(filepath.Base(filename))
	if filename == "" || filename == "." || filename == "/" {
		return Attachment{}, domain.ErrValidation.WithDetails(map[string]any{
			"file": "Nom de fichier invalide",
		})
	}

	// Le projet est verifie avant l'ecriture : la contrainte de cle etrangere
	// dirait la meme chose, mais apres avoir pose le fichier sur le disque.
	if _, err := s.q.GetProject(ctx, db.GetProjectParams{ID: projectID, ViewerID: uploader}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Attachment{}, domain.ErrNotFound
		}
		return Attachment{}, fmt.Errorf("lecture du projet : %w", err)
	}

	key, size, err := s.files.Save(content, s.maxFile)
	if err != nil {
		if errors.Is(err, storage.ErrTooLarge) {
			return Attachment{}, domain.ErrValidation.WithDetails(map[string]any{
				"file": fmt.Sprintf("Le fichier dépasse %d Mo", s.maxFile/(1<<20)),
			})
		}
		return Attachment{}, fmt.Errorf("ecriture de la piece jointe : %w", err)
	}

	if contentType == "" {
		contentType = "application/octet-stream"
	}

	row, err := s.q.CreateProjectFile(ctx, db.CreateProjectFileParams{
		ProjectID:   &projectID,
		Filename:    filename,
		ContentType: contentType,
		SizeBytes:   size,
		StorageKey:  key,
		UploadedBy:  &uploader,
	})
	if err != nil {
		_ = s.files.Remove(key)
		return Attachment{}, fmt.Errorf("enregistrement de la piece jointe : %w", err)
	}

	return Attachment{
		ID:          row.ID,
		Filename:    row.Filename,
		ContentType: row.ContentType,
		SizeBytes:   row.SizeBytes,
		CreatedAt:   row.CreatedAt,
	}, nil
}

// OpenFile rend la fiche d'une piece jointe et son contenu.
//
// A l'appelant de fermer le flux.
func (s *ProjectService) OpenFile(ctx context.Context, fileID uuid.UUID) (Attachment, io.ReadCloser, error) {
	row, err := s.q.GetAttachment(ctx, fileID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Attachment{}, nil, domain.ErrNotFound
		}
		return Attachment{}, nil, fmt.Errorf("lecture de la piece jointe : %w", err)
	}

	content, err := s.files.Open(row.StorageKey)
	if err != nil {
		return Attachment{}, nil, fmt.Errorf("ouverture de la piece jointe : %w", err)
	}

	return Attachment{
		ID:          row.ID,
		Filename:    row.Filename,
		ContentType: row.ContentType,
		SizeBytes:   row.SizeBytes,
		CreatedAt:   row.CreatedAt,
	}, content, nil
}

// DeleteFile efface la piece jointe, ligne et fichier.
func (s *ProjectService) DeleteFile(ctx context.Context, fileID uuid.UUID) error {
	row, err := s.q.DeleteAttachment(ctx, fileID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("suppression de la piece jointe : %w", err)
	}

	// Le fichier part apres la ligne : l'inverse laisserait, en cas d'echec de
	// la suppression en base, une fiche qui pointe vers un fichier absent.
	if err := s.files.Remove(row.StorageKey); err != nil {
		return fmt.Errorf("effacement du fichier : %w", err)
	}

	return nil
}

// ListFavorites rend les projets etoiles par un compte.
//
// C'est la barre laterale qui les demande, pas un ecran : la reponse est donc
// volontairement maigre et bornee par la requete. Elle n'est pas paginee — un
// raccourci qui aurait une page 2 ne serait plus un raccourci.
func (s *ProjectService) ListFavorites(ctx context.Context, viewer uuid.UUID) ([]ProjectShortcut, error) {
	rows, err := s.q.ListFavoriteProjects(ctx, viewer)
	if err != nil {
		return nil, fmt.Errorf("lecture des favoris : %w", err)
	}

	items := make([]ProjectShortcut, 0, len(rows))
	for _, row := range rows {
		items = append(items, ProjectShortcut{ID: row.ID, Name: row.Name, Status: row.Status, LogoURL: projectLogoURL(row.LogoKey)})
	}

	return items, nil
}

// SetFavorite pose ou retire l'etoile d'un projet pour un compte.
func (s *ProjectService) SetFavorite(ctx context.Context, projectID, userID uuid.UUID, on bool) error {
	if on {
		err := s.q.AddProjectFavorite(ctx, db.AddProjectFavoriteParams{UserID: userID, ProjectID: projectID})
		if err != nil {
			return fmt.Errorf("mise en favori : %w", err)
		}

		return nil
	}

	if err := s.q.RemoveProjectFavorite(ctx, db.RemoveProjectFavoriteParams{
		UserID:    userID,
		ProjectID: projectID,
	}); err != nil {
		return fmt.Errorf("retrait du favori : %w", err)
	}

	return nil
}

// ShareFile partage un fichier de projet avec le client, ou le reprend.
func (s *ProjectService) ShareFile(ctx context.Context, fileID uuid.UUID, shared bool) error {
	n, err := s.q.SetAttachmentShared(ctx, db.SetAttachmentSharedParams{ID: fileID, Shared: shared})
	if err != nil {
		return fmt.Errorf("partage du fichier : %w", err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}

	return nil
}

// cleanRepoURL normalise l'adresse du depot, ou refuse ce qui n'en est pas une.
func cleanRepoURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	normalized := NormalizeRepoURL(raw)
	if normalized == "" {
		return "", domain.ErrValidation.WithDetails(map[string]any{
			"repo_url": "Adresse de dépôt attendue : https://github.com/organisation/depot ou git@…",
		})
	}
	return normalized, nil
}
