import { render, screen } from '@testing-library/react';
import App from './App';
import { AuthProvider } from './context/AuthContext';

test('shows the sign-in screen when nobody is signed in', () => {
  render(
    <AuthProvider>
      <App />
    </AuthProvider>
  );
  expect(screen.getByText(/Evacuation Authority Portal/i)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: /Authenticate/i })).toBeInTheDocument();
});
