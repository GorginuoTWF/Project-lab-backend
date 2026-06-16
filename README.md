# Full-Stack User Management Application

A complete full-stack application demonstrating the connection between an **Angular 21** frontend, a **Go** backend server, and a **PostgreSQL** database.

## Architecture

\\\

   Angular Frontend       (Port 4200)
   - User List Display   
   - Add/Delete Users    

              HTTP (JSON)
              REST API
             

   Go Backend Server      (Port 8080)
   - CRUD Operations     
   - CORS Enabled        
   - Database Connection 

              SQL
             
             

   PostgreSQL Database    (Port 5432)
   - Users Table         
   - User Data Persistence

\\\

## Features

 **Backend (Go)**
- RESTful API with full CRUD operations
- PostgreSQL database integration
- CORS middleware for cross-origin requests
- Proper error handling and validation
- JSON request/response handling

 **Frontend (Angular 21)**
- Standalone components (modern Angular)
- HTTP client for API communication
- Angular signals for reactive state management
- Two-way data binding with FormsModule
- Real-time user list updates

 **Database (PostgreSQL)**
- Users table with ID and Name fields
- Persistent data storage
- Auto-increment ID generation

## Quick Start (3 Steps)

### 1. Database Setup
See SETUP.md for detailed instructions. Quick version:

\\\sql
CREATE DATABASE testdb;
\c testdb
CREATE TABLE users (id SERIAL PRIMARY KEY, name VARCHAR(255) NOT NULL);
INSERT INTO users (name) VALUES ('Bob'), ('Alice');
\\\

### 2. Run Backend (Terminal 1)
\\\powershell
cd c:\Users\knile\Documents\GO\sample-app
go run main.go
\\\

### 3. Run Frontend (Terminal 2)
\\\powershell
cd c:\Users\knile\Documents\GO\sample-app\frontend
npm install
npm start
\\\

Then open: **http://localhost:4200**

## API Endpoints

| Method | Endpoint | Description |
|--------|----------|-------------|
| GET | \/api/users\ | Get all users |
| POST | \/api/users\ | Create user |
| PUT | \/api/users/{id}\ | Update user |
| DELETE | \/api/users/{id}\ | Delete user |

## Key Fixes Applied

 CORS middleware for cross-origin requests
 Proper JSON Content-Type headers
 Comprehensive error handling
 PostgreSQL database integration
 Frontend HttpClient configuration
 Angular routing and components
 Form handling and data binding
 Real-time state management

## Technologies

- **Frontend**: Angular 21, TypeScript, RxJS
- **Backend**: Go 1.21+
- **Database**: PostgreSQL 12+
- **Build**: Angular CLI, npm, Go toolchain

## Troubleshooting

See SETUP.md for detailed troubleshooting guide.

---

For complete setup and troubleshooting, see **SETUP.md**
