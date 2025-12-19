package router

import (
	"net/http"

	"github.com/gorilla/mux"
	"github.com/rs/cors"

	"payment-service/handlers"
	"payment-service/middleware"
)

// SetupRouter configures all the routes for the application
func SetupRouter() http.Handler {
	r := mux.NewRouter()
	
	// Apply middleware
	r.Use(middleware.CorsMiddleware)
	
	// API routes
	api := r.PathPrefix("/api").Subrouter()
	
	// Stripe checkout session
	api.HandleFunc("/create-checkout-session", handlers.CreateCheckoutSessionHandler).Methods("POST")
	
	// Stripe webhook
	api.HandleFunc("/stripe/webhook", handlers.StripeWebhookHandler).Methods("POST")
	
	// Payment management
	api.HandleFunc("/payments", handlers.GetAllPaymentsHandler).Methods("GET")
	api.HandleFunc("/payments/{id}", handlers.GetPaymentByIDHandler).Methods("GET")
	api.HandleFunc("/payments/manual", handlers.CreateManualPaymentHandler).Methods("POST")
	api.HandleFunc("/payments/{id}", handlers.DeletePaymentByIDHandler).Methods("DELETE")
	api.HandleFunc("/payments", handlers.DeleteAllPaymentsHandler).Methods("DELETE")
	api.HandleFunc("/payments/cleanup", handlers.CleanupDuplicatePaymentsHandler).Methods("POST")
	api.HandleFunc("/payments/{id}/status", handlers.GetLatestPaymentStatusHandler).Methods("GET")
	api.HandleFunc("/payments/cleanup-transactions", handlers.CleanupDuplicatePaymentsByTransactionHandler).Methods("POST")
	
	// Settings management
	api.HandleFunc("/settings", handlers.GetSettingsHandler).Methods("GET")
	api.HandleFunc("/settings", handlers.CreateOrUpdateSettingsHandler).Methods("POST")
	
	// Health check
	api.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	}).Methods("GET")
	
	// Apply CORS middleware
	c := cors.New(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Content-Type", "Authorization"},
		AllowCredentials: true,
	})
	
	return c.Handler(r)
} 